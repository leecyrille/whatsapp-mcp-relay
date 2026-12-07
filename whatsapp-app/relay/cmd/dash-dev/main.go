// dash-dev runs only the dashboards, with no Access check, for building the app and testing the MCP server on a
// development machine. It listens on 127.0.0.1 only and never touches WhatsApp. Never run it on the home PC in
// place of wa-relay.
//
//	go run ./cmd/dash-dev -dir ./tmp-dash -port 18707 -token-file ./tmp-dash/token
//
// The agent API is at /agent (needs X-Dash-Token and X-Verified-Email); the app's is at /api/dash, as
// you@example.com, with events at /api/events.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"wa-relay/internal/dash"
)

type hub struct {
	mu   sync.Mutex
	subs map[chan []byte]bool
}

func (h *hub) publish(v any) {
	raw, _ := json.Marshal(v)
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- raw:
		default:
		}
	}
}

func main() {
	dir := flag.String("dir", "tmp-dash", "data folder")
	port := flag.Int("port", 18707, "port on 127.0.0.1")
	tokenFile := flag.String("token-file", "", "file holding the agent token (made if missing)")
	flag.Parse()
	h := &hub{subs: map[chan []byte]bool{}}
	store, err := dash.Open(*dir, h.publish, dash.Hooks{Alert: func(n dash.Notification, d dash.Dashboard) {
		log.Printf("alert: %s / %s", d.Name, n.Title)
	}})
	if err != nil {
		log.Fatal(err)
	}
	store.SetConnectorURL("https://n.example.com/mcp")
	token := "dev-token-0123456789abcdef0123456789"
	if *tokenFile != "" {
		if raw, err := os.ReadFile(*tokenFile); err == nil {
			token = strings.TrimSpace(string(raw))
		} else if err := os.WriteFile(*tokenFile, []byte(token), 0o600); err != nil {
			log.Fatal(err)
		}
	}
	agentMux := http.NewServeMux()
	dash.Mount(agentMux, "/agent", store, func(r *http.Request) dash.Caller {
		return dash.Caller{Email: strings.ToLower(r.Header.Get("X-Verified-Email")), Name: r.Header.Get("X-Agent-Name"), Agent: true}
	}, true)
	appMux := http.NewServeMux()
	dash.Mount(appMux, "/api/dash", store, func(*http.Request) dash.Caller { return dash.Caller{Email: "you@example.com"} }, false)
	appMux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		ch := make(chan []byte, 256)
		h.mu.Lock()
		h.subs[ch] = true
		h.mu.Unlock()
		defer func() { h.mu.Lock(); delete(h.subs, ch); h.mu.Unlock() }()
		flusher := w.(http.Flusher)
		fmt.Fprint(w, ": hello\n\n")
		flusher.Flush()
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
				fmt.Fprint(w, ": hb\n\n")
			case data := <-ch:
				fmt.Fprintf(w, "data: %s\n\n", data)
			}
			flusher.Flush()
		}
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/agent") {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Dash-Token")), []byte(token)) != 1 || !strings.Contains(r.Header.Get("X-Verified-Email"), "@") {
				http.Error(w, `{"error":"Unauthorized"}`, 401)
				return
			}
			agentMux.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		appMux.ServeHTTP(w, r)
	})
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(*port))
	log.Printf("dash-dev on http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, handler))
}

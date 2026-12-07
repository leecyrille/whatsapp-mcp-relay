package relay

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wa-relay/internal/dash"
)

// DashConfig turns on the agent side of the dashboards. The app's side is always there.
type DashConfig struct {
	// AgentPort is where the dashboards MCP server reaches the relay, on 127.0.0.1 only.
	AgentPort int `json:"agent_port"`
	// AgentTokenFile is the shared secret between the relay and the MCP server, made on first use.
	AgentTokenFile string `json:"agent_token_file"`
	// Admins are agent logins that see and manage everything, set on first start. After that the app's
	// settings decide; this never demotes anyone.
	Admins []string `json:"admins,omitempty"`
	// ConnectorURL is the MCP connector's public address, such as https://n.example.com/mcp. The app puts it
	// in the prompt that connects a new agent.
	ConnectorURL string `json:"connector_url,omitempty"`
}

const (
	// AgentTokenHeader authenticates the dashboards MCP server to the relay.
	AgentTokenHeader = "X-Dash-Token"
	// AgentNameHeader is how the MCP server says which agent it is, such as "Claude (work)".
	AgentNameHeader = "X-Agent-Name"
)

func (c *DashConfig) validate() error {
	if c == nil {
		return nil
	}
	if c.AgentPort < 1024 || c.AgentPort > 65535 {
		return errors.New("dashboards.agent_port out of range")
	}
	if c.AgentTokenFile == "" {
		return errors.New("dashboards.agent_token_file is required")
	}
	if c.ConnectorURL != "" && !strings.HasPrefix(c.ConnectorURL, "https://") {
		return errors.New("dashboards.connector_url must start with https://")
	}
	return nil
}

// userCaller is the person signed in to the app.
func userCaller(r *http.Request) dash.Caller {
	email, _ := r.Context().Value(emailKey{}).(string)
	return dash.Caller{Email: email}
}

// agentCaller is the agent the MCP server vouched for. The MCP server sits behind the Access gateway, which
// verified the email; the token proves the request came from that server.
func agentCaller(r *http.Request) dash.Caller {
	name := strings.Join(strings.Fields(r.Header.Get(AgentNameHeader)), " ")
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	return dash.Caller{Email: strings.ToLower(strings.TrimSpace(r.Header.Get(EmailHeader))), Name: name, Agent: true}
}

// agentHandler is the dashboards API for the MCP server. It refuses anything without the shared token and a
// verified email, and anything that came from a browser.
func (s *Server) agentHandler(token string) http.Handler {
	mux := http.NewServeMux()
	dash.Mount(mux, "/agent", s.dash, agentCaller, true)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		got := r.Header.Get(AgentTokenHeader)
		email := strings.TrimSpace(r.Header.Get(EmailHeader))
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 || r.Header.Get("Origin") != "" {
			s.writeLog(map[string]any{"t": time.Now().Format(time.RFC3339), "agent": true, "method": r.Method, "path": r.URL.Path, "result": 401})
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}
		if !strings.Contains(email, "@") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no verified email"})
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		mux.ServeHTTP(rec, r)
		s.writeLog(map[string]any{
			"t": time.Now().Format(time.RFC3339), "agent": true, "email": strings.ToLower(email), "name": r.Header.Get(AgentNameHeader),
			"method": r.Method, "path": r.URL.Path, "result": rec.status,
		})
	})
}

// runAgentAPI serves the agent side until ctx ends.
func (s *Server) runAgentAPI(ctx context.Context) error {
	if s.cfg.Dash == nil {
		return nil
	}
	token, err := EnsureToken(s.cfg.Dash.AgentTokenFile)
	if err != nil {
		return fmt.Errorf("dashboards token: %w", err)
	}
	srv := &http.Server{
		Addr:              net.JoinHostPort("127.0.0.1", strconv.Itoa(s.cfg.Dash.AgentPort)),
		Handler:           s.agentHandler(token),
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.dash.Prune()
			}
		}
	}()
	return srv.ListenAndServe()
}

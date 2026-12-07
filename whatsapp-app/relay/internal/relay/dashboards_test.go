package relay

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wa-relay/internal/dash"
)

func TestTheAgentPortNeedsTheTokenAndAVerifiedEmail(t *testing.T) {
	dir := t.TempDir()
	store, err := dash.Open(filepath.Join(dir, "dash"), nil, dash.Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: Config{CallsLog: filepath.Join(dir, "calls.jsonl")}, dash: store}
	// Windows can't remove the temp folder while the log is open.
	t.Cleanup(func() {
		if s.logFile != nil {
			s.logFile.Close()
		}
	})
	h := s.agentHandler("secret-token-0123456789abcdef0123")
	do := func(token, email, origin string) int {
		req := httptest.NewRequest("POST", "/agent/notify", strings.NewReader(`{"dashboard":"general","title":"Hi"}`))
		if token != "" {
			req.Header.Set(AgentTokenHeader, token)
		}
		if email != "" {
			req.Header.Set(EmailHeader, email)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	if code := do("", "a@b.c", ""); code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", code)
	}
	if code := do("wrong", "a@b.c", ""); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", code)
	}
	if code := do("secret-token-0123456789abcdef0123", "a@b.c", "https://evil.example"); code != http.StatusUnauthorized {
		t.Fatalf("from a browser: %d", code)
	}
	if code := do("secret-token-0123456789abcdef0123", "", ""); code != http.StatusBadRequest {
		t.Fatalf("no email: %d", code)
	}
	if code := do("secret-token-0123456789abcdef0123", "Bot@Example.com", ""); code != 200 {
		t.Fatalf("good call: %d", code)
	}
	list, _ := store.List(dash.Filter{})
	if len(list) != 1 || list[0].Agent != "bot@example.com" {
		t.Fatalf("card %+v", list)
	}
	logged, _ := os.ReadFile(filepath.Join(dir, "calls.jsonl"))
	if !strings.Contains(string(logged), `"agent":true`) || strings.Contains(string(logged), "secret-token") {
		t.Fatalf("log: %s", logged)
	}
}

func TestDashConfigIsChecked(t *testing.T) {
	if err := (&DashConfig{AgentPort: 80, AgentTokenFile: "x"}).validate(); err == nil {
		t.Fatal("low port accepted")
	}
	if err := (&DashConfig{AgentPort: 18707}).validate(); err == nil {
		t.Fatal("missing token file accepted")
	}
	var none *DashConfig
	if err := none.validate(); err != nil {
		t.Fatal(err)
	}
}

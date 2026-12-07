package dash

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

var agent = Caller{Email: "bot@example.com", Name: "Claude (test)", Agent: true}
var user = Caller{Email: "me@example.com"}

type recorder struct {
	mu     sync.Mutex
	events []map[string]any
}

func (r *recorder) publish(v any) {
	raw, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	r.mu.Lock()
	r.events = append(r.events, m)
	r.mu.Unlock()
}

func (r *recorder) ops() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, e := range r.events {
		out = append(out, e["op"].(string))
	}
	return out
}

func open(t *testing.T) (*Store, *recorder, string) {
	t.Helper()
	dir := t.TempDir()
	rec := &recorder{}
	s, err := Open(dir, rec.publish, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	return s, rec, dir
}

func strp(s string) *string { return &s }

func TestStartsWithOneBoardAndKeepsWhatIsMade(t *testing.T) {
	s, _, dir := open(t)
	if b := s.Boards(); len(b.Dashboards) != 1 || b.Dashboards[0].ID != "general" {
		t.Fatalf("start: %+v", b.Dashboards)
	}
	d, err := s.CreateDashboard(agent, BoardSpec{Name: strp("Ski Club Rocky/Woody"), Color: strp("#E5484D")})
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "ski-club-rocky-woody" || d.Color != "#e5484d" || d.CreatedBy != agent.Email {
		t.Fatalf("made %+v", d)
	}
	if _, err := s.CreateDashboard(agent, BoardSpec{Name: strp("ski club rocky/woody")}); err == nil {
		t.Fatal("a second board with the same name was allowed")
	}
	again, err := Open(dir, nil, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Boards().Dashboards) != 2 {
		t.Fatal("board not saved")
	}
}

func TestNotifyChecksAndCleans(t *testing.T) {
	s, _, _ := open(t)
	bad := []Notification{
		{},
		{Title: "x", Priority: "huge"},
		{Title: "x", Buttons: []Button{{Label: ""}}},
		{Title: "x", Link: "javascript:alert(1)"},
		{Title: "x", Images: []Image{{Media: "m_000000000000000000000000"}}},
		{Title: "x", Sound: "nope"},
		{Title: "x", Style: "nope"},
	}
	for i, n := range bad {
		if _, _, err := s.Notify(agent, "general", n, false); err == nil {
			t.Errorf("bad notification %d accepted", i)
		}
	}
	if _, _, err := s.Notify(agent, "nowhere", Notification{Title: "x"}, false); err == nil {
		t.Error("unknown board accepted")
	}
	n, created, err := s.Notify(agent, "General", Notification{
		Title: "  New   order ", Fields: []Field{{Label: "Order", Value: "#1042"}, {}},
		Buttons: []Button{{Label: "Print label", Style: "primary"}, {Label: "Print label"}}, AllowCustom: true, Sound: "cash", Style: "shipping",
	}, false)
	if err != nil || !created {
		t.Fatal(err)
	}
	if n.Title != "New order" || len(n.Fields) != 1 || n.Priority != "normal" || n.Status != "open" || n.Agent != agent.Email || n.AgentName != agent.Name {
		t.Fatalf("cleaned %+v", n)
	}
	if n.Buttons[0].ID != "print-label" || n.Buttons[1].ID == n.Buttons[0].ID {
		t.Fatalf("button ids %+v", n.Buttons)
	}
}

func TestAKeyUpdatesTheSameCardAndKeepsReplies(t *testing.T) {
	s, _, _ := open(t)
	first, _, _ := s.Notify(agent, "general", Notification{Title: "Order 1", Key: "order-1", AllowCustom: true}, false)
	if _, _, err := s.Respond(user, first.ID, "", "on it"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetStatus(user, first.ID, "done", nil, ""); err != nil {
		t.Fatal(err)
	}
	second, created, err := s.Notify(agent, "general", Notification{Title: "Order 1 (paid)", Key: "order-1"}, false)
	if err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if second.ID != first.ID || second.Title != "Order 1 (paid)" || len(second.Thread) != 1 || second.Status != "done" {
		t.Fatalf("upsert %+v", second)
	}
}

func TestRepliesReachTheAgentUntilAcknowledged(t *testing.T) {
	s, rec, _ := open(t)
	n, _, _ := s.Notify(agent, "general", Notification{Title: "Refund?", Buttons: []Button{{Label: "Refund", Reply: "Refund in full", Resolve: true}}, AllowCustom: true}, false)
	other, _, _ := s.Notify(Caller{Email: "gpt@example.com", Agent: true}, "general", Notification{Title: "Other", AllowCustom: true}, false)
	if _, _, err := s.Respond(user, n.ID, "nope", ""); err == nil {
		t.Fatal("unknown button accepted")
	}
	if _, _, err := s.Respond(user, n.ID, "", ""); err == nil {
		t.Fatal("empty reply accepted")
	}
	card, e, err := s.Respond(user, n.ID, "refund", "")
	if err != nil {
		t.Fatal(err)
	}
	if e.Text != "Refund in full" || e.Label != "Refund" || card.Status != "done" || card.SeenAt == nil {
		t.Fatalf("reply %+v card %+v", e, card)
	}
	_, _, _ = s.Respond(user, other.ID, "", "later")
	mine := s.Pending(agent, false)
	if len(mine) != 1 || mine[0].Notification != n.ID {
		t.Fatalf("pending %+v", mine)
	}
	if all := s.Pending(agent, true); len(all) != 2 {
		t.Fatalf("all pending %+v", all)
	}
	if _, err := s.AgentReply(agent, n.ID, "Refunded $42", true); err != nil {
		t.Fatal(err)
	}
	if left := s.Pending(agent, false); len(left) != 0 {
		t.Fatalf("still pending %+v", left)
	}
	got, _ := s.Get(n.ID)
	if len(got.Thread) != 2 || got.Thread[1].From != "agent" || got.Thread[0].HandledBy != agent.Email {
		t.Fatalf("thread %+v", got.Thread)
	}
	if !strings.Contains(strings.Join(rec.ops(), ","), "card") {
		t.Fatal("no card events")
	}
}

func TestCustomRepliesCanBeTurnedOff(t *testing.T) {
	s, _, _ := open(t)
	n, _, _ := s.Notify(agent, "general", Notification{Title: "Yes or no", Buttons: []Button{{Label: "Yes"}}}, false)
	if _, _, err := s.Respond(user, n.ID, "", "maybe"); err == nil {
		t.Fatal("custom reply accepted when turned off")
	}
}

func TestWaitWakesOnAReply(t *testing.T) {
	s, _, _ := open(t)
	n, _, _ := s.Notify(agent, "general", Notification{Title: "Ship today?", AllowCustom: true}, false)
	start := time.Now()
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _, _ = s.Respond(user, n.ID, "", "yes")
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, fresh, err := s.Wait(ctx, n.ID, start)
	if err != nil || len(fresh) != 1 || fresh[0].Text != "yes" {
		t.Fatalf("fresh %+v err %v", fresh, err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	_, fresh, _ = s.Wait(ctx2, n.ID, time.Now())
	if len(fresh) != 0 {
		t.Fatal("timed-out wait returned replies")
	}
}

func TestUpdateReplacesOnlyWhatIsSent(t *testing.T) {
	s, _, _ := open(t)
	n, _, _ := s.Notify(agent, "general", Notification{Title: "A", Summary: "sum", Fields: []Field{{Label: "x", Value: "1"}}, Email: &Email{Subject: "Hi", Body: "body"}}, false)
	got, err := s.Update(agent, n.ID, json.RawMessage(`{"title":"B","fields":[{"label":"y","value":"2"}],"status":"done","agent":"evil@example.com"}`), false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "B" || got.Summary != "sum" || len(got.Fields) != 1 || got.Fields[0].Label != "y" || got.Email.Body != "body" {
		t.Fatalf("update %+v", got)
	}
	if got.Status != "open" || got.Agent != agent.Email {
		t.Fatal("update changed protected fields")
	}
}

func TestDeletingABoardMovesOrDeletesItsCards(t *testing.T) {
	s, rec, _ := open(t)
	_, _ = s.CreateDashboard(agent, BoardSpec{Name: strp("PLT")})
	_, _ = s.CreateDashboard(agent, BoardSpec{Name: strp("Old")})
	a, _, _ := s.Notify(agent, "plt", Notification{Title: "a"}, false)
	b, _, _ := s.Notify(agent, "old", Notification{Title: "b"}, false)
	if n, err := s.DeleteDashboard("plt", "general"); err != nil || n != 1 {
		t.Fatalf("moved %d %v", n, err)
	}
	if got, _ := s.Get(a.ID); got.Dashboard != "general" {
		t.Fatal("card not moved")
	}
	if _, err := s.DeleteDashboard("old", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(b.ID); ok {
		t.Fatal("card not deleted")
	}
	if !strings.Contains(strings.Join(rec.ops(), ","), "removed") {
		t.Fatal("no removed event")
	}
}

var png1x1 = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

func TestMediaIsTypedByItsBytes(t *testing.T) {
	s, _, _ := open(t)
	if _, err := s.SaveMedia("x.html", "image/png", []byte("<html><script>alert(1)</script>")); err == nil {
		t.Fatal("HTML stored as a picture")
	}
	m, err := s.SaveMedia("dot.png", "text/plain", png1x1)
	if err != nil || m.Type != "image/png" {
		t.Fatalf("png %+v %v", m, err)
	}
	n, _, err := s.Notify(agent, "general", Notification{Title: "pic", Images: []Image{{Media: m.ID, Caption: "dot"}}}, false)
	if err != nil || len(n.Images) != 1 {
		t.Fatal(err)
	}
	if _, err := s.AddSound(agent, "Dot", m.ID); err == nil {
		t.Fatal("a picture was accepted as a sound")
	}
	mp3 := append([]byte{0xFF, 0xFB, 0x90, 0x64}, make([]byte, 400)...)
	snd, err := s.SaveMedia("ding.mp3", "audio/mpeg", mp3)
	if err != nil {
		t.Fatal(err)
	}
	sound, err := s.AddSound(agent, "Ka-ching", snd.ID)
	if err != nil || sound.ID != "ka-ching" {
		t.Fatalf("sound %+v %v", sound, err)
	}
	if _, _, err := s.Notify(agent, "general", Notification{Title: "x", Sound: "ka-ching"}, false); err != nil {
		t.Fatal(err)
	}
}

func TestStyles(t *testing.T) {
	s, _, _ := open(t)
	if _, err := s.SaveStyle(agent, Style{Name: "Urgent"}); err == nil {
		t.Fatal("built-in name reused")
	}
	st, err := s.SaveStyle(agent, Style{Name: "Shop order", Accent: "#ff8800", Icon: "🕹️", Effect: "glow"})
	if err != nil || st.ID != "shop-order" {
		t.Fatalf("%+v %v", st, err)
	}
	st2, err := s.SaveStyle(agent, Style{Name: "shop order", Accent: "#000000"})
	if err != nil || st2.ID != st.ID {
		t.Fatal("same name didn't replace")
	}
	if err := s.DeleteStyle(st.ID); err != nil {
		t.Fatal(err)
	}
}

func TestHandoffsGoToAnInboxAndTheHandoffBoard(t *testing.T) {
	s, _, _ := open(t)
	if _, _, _, err := s.Handoff(agent, Notification{Title: "x", Inbox: "plt-b"}); err == nil {
		t.Fatal("handoff to a missing inbox accepted")
	}
	in, created, err := s.SaveInbox(agent, InboxSpec{Name: "PLT B", WakeSession: strp("session_01abc")})
	if err != nil || !created || in.ID != "plt-b" {
		t.Fatalf("%+v %v", in, err)
	}
	if _, _, err := s.SaveInbox(agent, InboxSpec{Name: "PLT B", WakeTask: strp("trig 1; rm")}); err == nil {
		t.Fatal("bad wake id accepted")
	}
	n, _, got, err := s.Handoff(agent, Notification{Title: "Finish the relay test plan", Inbox: "PLT B", From: "PLT A", Data: `{"goal":"x"}`, AllowCustom: true})
	if err != nil || got.WakeSession != "session_01abc" || n.Dashboard != HandoffBoard || n.Inbox != "plt-b" {
		t.Fatalf("%+v %+v %v", n, got, err)
	}
	list, err := s.List(Filter{Inbox: "plt b"})
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	if _, err := s.List(Filter{Inbox: "nope"}); err == nil {
		t.Fatal("unknown inbox listed")
	}
}

func TestAgentRoutes(t *testing.T) {
	s, _, _ := open(t)
	mux := http.NewServeMux()
	Mount(mux, "/agent", s, func(*http.Request) Caller { return agent }, true)
	do := func(method, path, body string) map[string]any {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out == nil {
			out = map[string]any{}
		}
		out["_status"] = float64(w.Code)
		return out
	}
	r := do("POST", "/agent/notify", `{"dashboard":"general","title":"Hello","email":{"subject":"Hi","body":"long text"}}`)
	if r["_status"] != 200.0 {
		t.Fatalf("%v", r)
	}
	card := r["card"].(map[string]any)
	if card["allow_custom"] != true {
		t.Fatal("custom replies not on by default")
	}
	email := card["email"].(map[string]any)
	if _, ok := email["body"]; ok || email["has_body"] != true {
		t.Fatalf("list card carried the email text: %v", email)
	}
	id := card["id"].(string)
	full := do("GET", "/agent/cards/"+id, "")
	if full["email"].(map[string]any)["body"] != "long text" {
		t.Fatal("full card lacks the email")
	}
	if r := do("POST", "/agent/cards/"+id+"/respond", `{"text":"x"}`); r["_status"] == 200.0 {
		t.Fatal("agents can answer on the user's behalf")
	}
	if r := do("GET", "/agent", ""); r["_status"] != 200.0 || len(r["cards"].([]any)) != 1 {
		t.Fatalf("overview %v", r)
	}
	w := do("GET", "/agent/cards/"+id+"/wait?timeout=1", "")
	if w["replied"] != false {
		t.Fatalf("wait %v", w)
	}
}

func TestPermissions(t *testing.T) {
	s, _, _ := open(t)
	admin := Caller{Email: "boss@example.com", Agent: true}
	if err := s.SeedAdmins([]string{"Boss@Example.com"}); err != nil {
		t.Fatal(err)
	}
	other := Caller{Email: "gpt@example.com", Agent: true}
	mux := http.NewServeMux()
	var as Caller
	Mount(mux, "/agent", s, func(*http.Request) Caller { return as }, true)
	do := func(c Caller, method, path, body string) (int, map[string]any) {
		as = c
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	_, r := do(agent, "POST", "/agent/notify", `{"dashboard":"general","title":"Mine","key":"k1"}`)
	mine := r["card"].(map[string]any)["id"].(string)

	// Another login can't see it, change it, take it over by key, or wait on it.
	if code, _ := do(other, "GET", "/agent/cards/"+mine, ""); code != 404 {
		t.Fatalf("other saw it: %d", code)
	}
	if _, r := do(other, "GET", "/agent/cards", ""); len(r["cards"].([]any)) != 0 {
		t.Fatal("other listed it")
	}
	if code, _ := do(other, "POST", "/agent/notify", `{"dashboard":"general","title":"Hijack","key":"k1"}`); code != 403 {
		t.Fatalf("key takeover: %d", code)
	}
	if code, _ := do(other, "DELETE", "/agent/cards/"+mine, ""); code != 404 {
		t.Fatalf("other deleted: %d", code)
	}
	// The admin sees everything and the login shows up for the user to set.
	if code, _ := do(admin, "GET", "/agent/cards/"+mine, ""); code != 200 {
		t.Fatalf("admin: %d", code)
	}
	if len(s.Accounts()) != 3 {
		t.Fatalf("accounts %+v", s.Accounts())
	}
	// The user lets the other login read this agent's cards, but only on PLT.
	_, _ = s.CreateDashboard(user, BoardSpec{Name: strp("PLT")})
	if _, err := s.SaveAccount(Account{Email: other.Email, SeeAgents: []string{agent.Email}, Boards: []string{"plt"}}); err != nil {
		t.Fatal(err)
	}
	if code, _ := do(other, "GET", "/agent/cards/"+mine, ""); code != 404 {
		t.Fatal("board limit ignored")
	}
	_, r = do(agent, "POST", "/agent/notify", `{"dashboard":"plt","title":"PLT one"}`)
	plt := r["card"].(map[string]any)["id"].(string)
	if code, _ := do(other, "GET", "/agent/cards/"+plt, ""); code != 200 {
		t.Fatal("see_agents ignored")
	}
	if code, _ := do(other, "PATCH", "/agent/cards/"+plt, `{"title":"x"}`); code != 403 {
		t.Fatal("other changed a card it only reads")
	}
	if code, _ := do(other, "POST", "/agent/notify", `{"dashboard":"general","title":"x"}`); code != 403 {
		t.Fatal("posted outside its boards")
	}
	if _, r := do(other, "GET", "/agent/boards", ""); len(r["dashboards"].([]any)) != 1 || r["accounts"] != nil {
		t.Fatalf("boards %v", r)
	}
	// Managing can be taken away, and a blocked login gets nothing.
	if _, err := s.SaveAccount(Account{Email: other.Email}); err != nil {
		t.Fatal(err)
	}
	if code, _ := do(other, "POST", "/agent/boards", `{"name":"Nope"}`); code != 403 {
		t.Fatal("created a board without manage rights")
	}
	if _, err := s.SaveAccount(Account{Email: other.Email, Blocked: true}); err != nil {
		t.Fatal(err)
	}
	if code, _ := do(other, "GET", "/agent/boards", ""); code != 403 {
		t.Fatal("blocked login got in")
	}
	// Agents can't reach the rights at all.
	if code, _ := do(admin, "PUT", "/agent/accounts", `{"email":"gpt@example.com","admin":true}`); code != 404 && code != 405 {
		t.Fatalf("agent changed rights: %d", code)
	}
}

func TestIconWords(t *testing.T) {
	for in, want := range map[string]string{"package": "📦", " Briefcase ": "💼", "🎱": "🎱", "zzz": "zzz", "": ""} {
		if got := iconFor(in); got != want {
			t.Errorf("iconFor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestActionOptionsCarryLongLabelsAndDetail(t *testing.T) {
	s, _, _ := open(t)
	label := "Begin to troubleshoot and investigate a firmware solution"
	n, _, err := s.Notify(agent, "general", Notification{Title: "Encoder drops inputs", Buttons: []Button{
		{Label: label, Detail: "Read the logs, reproduce on the bench, and propose a fix.", Reply: "Start the firmware investigation."},
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if b := n.Buttons[0]; b.Label != label || b.Detail == "" || b.ID == "" {
		t.Fatalf("option not kept: %+v", b)
	}
	_, _, err = s.Notify(agent, "general", Notification{Title: "x", Buttons: []Button{{Label: "y", Detail: strings.Repeat("z", maxButtonDetail+1)}}}, false)
	if err == nil {
		t.Fatal("an over-long detail was let through")
	}
}

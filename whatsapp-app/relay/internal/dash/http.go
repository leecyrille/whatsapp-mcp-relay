package dash

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxBody = 4 << 20 // A card with a long email copy and its HTML.

// CallerFunc says who made a request. The relay fills it in from the verified login.
type CallerFunc func(r *http.Request) Caller

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
}

func read(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(into); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "bad request"})
		return false
	}
	return true
}

var (
	errNoCard   = errors.New("there is no such notification, or this login can't see it")
	errNoManage = errors.New("this login isn't allowed to manage dashboards, inboxes, sounds or styles; the user can allow it in the app")
	errNoBoard  = errors.New("this login isn't allowed to use that dashboard")
	errNoInbox  = errors.New("this login isn't allowed to read that inbox")
	errNoChange = errors.New("only the agent that posted a card (or an admin login) can change or delete it")
)

// Mount adds the dashboard routes under prefix, such as /api/dash for the app or /agent for the MCP server.
// The agent routes add posting, replies to wait on, and uploads, and every one is limited by the login's
// rights (access.go); the app's add answering cards and setting those rights.
func Mount(mux *http.ServeMux, prefix string, s *Store, who CallerFunc, agent bool) {
	type handler func(w http.ResponseWriter, r *http.Request, c Caller, p Perm)
	route := func(pattern string, h handler) {
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" "+prefix+path, func(w http.ResponseWriter, r *http.Request) {
			c := who(r)
			p, err := s.Perms(c)
			if err != nil {
				fail(w, 403, err)
				return
			}
			if c.Agent {
				c.Name = s.NameFor(c)
			}
			h(w, r, c, p)
		})
	}
	// card finds a card this login may see, answering 404 for one it can't, so it can't learn the card exists.
	card := func(w http.ResponseWriter, r *http.Request, p Perm) (Notification, bool) {
		n, ok := s.Get(r.PathValue("id"))
		if !ok || !p.CanSee(&n) {
			fail(w, 404, errNoCard)
			return Notification{}, false
		}
		return n, true
	}
	visible := func(p Perm, list []Notification) []Notification {
		out := []Notification{}
		for i := range list {
			if p.CanSee(&list[i]) {
				out = append(out, list[i])
			}
		}
		return out
	}
	boards := func(p Perm) Boards {
		b := s.Boards()
		if !agent {
			return b
		}
		b.Accounts = nil
		kept := []Dashboard{}
		for _, d := range b.Dashboards {
			if p.CanUseBoard(d.ID) {
				kept = append(kept, d)
			}
		}
		b.Dashboards = kept
		return b
	}

	route("GET ", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		open, _ := s.List(Filter{Status: "open", Limit: 1000})
		recent, _ := s.List(Filter{Status: "resolved", Since: s.now().Add(-7 * 24 * time.Hour), Limit: 300})
		snoozed, _ := s.List(Filter{Status: "snoozed", Limit: 300})
		cards := visible(p, append(append(open, snoozed...), recent...))
		writeJSON(w, 200, map[string]any{"boards": boards(p), "cards": cards})
	})
	route("GET /boards", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		writeJSON(w, 200, boards(p))
	})
	route("GET /me", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		writeJSON(w, 200, map[string]any{"account": p.Account, "admin": p.Admin(), "sees_all": p.SeesAll(), "can_manage": p.CanManage()})
	})
	route("POST /boards", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if !p.CanManage() {
			fail(w, 403, errNoManage)
			return
		}
		var spec BoardSpec
		if !read(w, r, &spec) {
			return
		}
		d, err := s.CreateDashboard(c, spec)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "dashboard": d})
	})
	route("PATCH /boards/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		var spec BoardSpec
		if !read(w, r, &spec) {
			return
		}
		if !p.CanManage() {
			fail(w, 403, errNoManage)
			return
		}
		if b, ok := s.boardID(r.PathValue("id")); ok && !p.CanUseBoard(b) {
			fail(w, 403, errNoBoard)
			return
		}
		d, err := s.UpdateDashboard(r.PathValue("id"), spec)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "dashboard": d})
	})
	route("DELETE /boards/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if !p.CanManage() {
			fail(w, 403, errNoManage)
			return
		}
		if b, ok := s.boardID(r.PathValue("id")); ok && !p.CanUseBoard(b) {
			fail(w, 403, errNoBoard)
			return
		}
		moveTo := r.URL.Query().Get("move_to")
		if moveTo != "" {
			if b, ok := s.boardID(moveTo); ok && !p.CanUseBoard(b) {
				fail(w, 403, errNoBoard)
				return
			}
		}
		// A login that can't see every card mustn't delete cards it can't see along with the board.
		if agent && !p.SeesAll() && moveTo == "" {
			if b, ok := s.boardID(r.PathValue("id")); ok {
				all, _ := s.List(Filter{Dashboard: b, Status: "all", Limit: 1000})
				for i := range all {
					if !p.CanChange(&all[i]) {
						fail(w, 403, errors.New("that dashboard holds other agents' cards; move them with move_cards_to, or ask the user"))
						return
					}
				}
			}
		}
		n, err := s.DeleteDashboard(r.PathValue("id"), moveTo)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "cards_affected": n})
	})
	route("GET /cards", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		q := r.URL.Query()
		f := Filter{Dashboard: q.Get("dashboard"), Status: q.Get("status"), Agent: q.Get("agent"), Query: q.Get("q"), Inbox: q.Get("inbox")}
		f.Limit, _ = strconv.Atoi(q.Get("limit"))
		if since := q.Get("since"); since != "" {
			t, err := time.Parse(time.RFC3339, since)
			if err != nil {
				fail(w, 400, errBadTime)
				return
			}
			f.Since = t
		}
		if f.Inbox != "" {
			if in, ok := s.Inbox(f.Inbox); ok && !p.CanReadInbox(in.ID) {
				fail(w, 403, errNoInbox)
				return
			}
		}
		want := f.Limit
		if want <= 0 || want > 1000 {
			want = 200
		}
		f.Limit = 1000 // Filtered below, so ask for more first.
		list, err := s.List(f)
		if err != nil {
			fail(w, 400, err)
			return
		}
		list = visible(p, list)
		if len(list) > want {
			list = list[:want]
		}
		writeJSON(w, 200, map[string]any{"cards": list})
	})
	route("GET /cards/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if n, ok := card(w, r, p); ok {
			writeJSON(w, 200, n)
		}
	})
	route("POST /cards/{id}/status", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if _, ok := card(w, r, p); !ok {
			return
		}
		var req struct {
			Status string     `json:"status"`
			Until  *time.Time `json:"until"`
			Note   string     `json:"note"`
		}
		if !read(w, r, &req) {
			return
		}
		n, err := s.SetStatus(c, r.PathValue("id"), req.Status, req.Until, req.Note)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "card": n.Card()})
	})
	route("DELETE /cards/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		n, ok := card(w, r, p)
		if !ok {
			return
		}
		if !p.CanChange(&n) {
			fail(w, 403, errNoChange)
			return
		}
		if err := s.Delete(n.ID); err != nil {
			fail(w, 404, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	route("GET /media/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		path, m, err := s.MediaPath(r.PathValue("id"))
		if err != nil || (agent && !s.mediaVisible(p, m.ID)) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", m.Type)
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		// Content-addressed, so it never changes.
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeFile(w, r, path)
	})
	route("POST /styles", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		var st Style
		if !read(w, r, &st) {
			return
		}
		if s.styleExists(st.Name) && !p.CanManage() {
			fail(w, 403, errNoManage)
			return
		}
		out, err := s.SaveStyle(c, st)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "style": out})
	})
	route("DELETE /styles/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if !p.CanManage() {
			fail(w, 403, errNoManage)
			return
		}
		if err := s.DeleteStyle(r.PathValue("id")); err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	route("POST /media", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxImageBytes+1))
		if err != nil {
			fail(w, 413, errTooBig)
			return
		}
		m, err := s.SaveMedia(r.URL.Query().Get("name"), r.Header.Get("Content-Type"), data)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "media": m})
	})
	route("POST /sounds", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		var req struct {
			Name  string `json:"name"`
			Media string `json:"media"`
		}
		if !read(w, r, &req) {
			return
		}
		snd, err := s.AddSound(c, req.Name, req.Media)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "sound": snd})
	})
	route("DELETE /sounds/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if !p.CanManage() {
			fail(w, 403, errNoManage)
			return
		}
		if err := s.DeleteSound(r.PathValue("id")); err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	route("POST /inboxes", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		var spec InboxSpec
		if !read(w, r, &spec) {
			return
		}
		// Changing an existing inbox (where its wake-ups go) needs the right to read it, or to manage.
		if in, ok := s.Inbox(spec.Name); ok && !p.CanManage() && !p.CanReadInbox(in.ID) {
			fail(w, 403, errNoInbox)
			return
		}
		in, created, err := s.SaveInbox(c, spec)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "created": created, "inbox": in})
	})
	route("DELETE /inboxes/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if !p.CanManage() {
			fail(w, 403, errNoManage)
			return
		}
		if err := s.DeleteInbox(r.PathValue("id")); err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})

	route("GET /shipments", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		sh := s.shipments()
		if sh == nil {
			writeJSON(w, 200, ShipmentsDoc{Limits: DefaultShipLimits, Shipments: []ShipmentView{}})
			return
		}
		// The list holds every customer's name, so an agent needs the same rights as for all cards.
		if !p.SeesAll() || !p.CanUseBoard(sh.board) {
			fail(w, 403, errNoBoard)
			return
		}
		writeJSON(w, 200, sh.Doc())
	})

	if !agent {
		ships := func(h func(w http.ResponseWriter, r *http.Request, sh *Shipments) error) handler {
			return func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
				sh := s.shipments()
				if sh == nil {
					fail(w, 404, errors.New("shipment tracking isn't set up on the home PC"))
					return
				}
				if err := h(w, r, sh); err != nil {
					fail(w, 400, err)
					return
				}
				writeJSON(w, 200, sh.Doc())
			}
		}
		route("POST /shipments/refresh", ships(func(w http.ResponseWriter, r *http.Request, sh *Shipments) error {
			_ = sh.Sync(r.Context()) // What went wrong is in the answer, beside the last good list.
			return nil
		}))
		route("POST /shipments/{id}/sorted", ships(func(w http.ResponseWriter, r *http.Request, sh *Shipments) error {
			var req struct {
				Sorted bool `json:"sorted"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
				return errors.New("bad request")
			}
			return sh.SetSorted(r.PathValue("id"), req.Sorted)
		}))
		route("PUT /shipments/limits", ships(func(w http.ResponseWriter, r *http.Request, sh *Shipments) error {
			var l ShipLimits
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&l); err != nil {
				return errors.New("bad request")
			}
			return sh.SetLimits(l)
		}))
		route("POST /cards/{id}/respond", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
			var req struct {
				Button string `json:"button"`
				Text   string `json:"text"`
			}
			if !read(w, r, &req) {
				return
			}
			n, e, err := s.Respond(c, r.PathValue("id"), req.Button, req.Text)
			if err != nil {
				fail(w, 400, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "card": n.Card(), "reply": e})
		})
		route("POST /seen", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
			var req struct {
				IDs []string `json:"ids"`
			}
			if !read(w, r, &req) {
				return
			}
			if len(req.IDs) > 1000 {
				req.IDs = req.IDs[:1000]
			}
			s.MarkSeen(req.IDs)
			writeJSON(w, 200, map[string]any{"ok": true})
		})
		route("GET /accounts", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
			writeJSON(w, 200, map[string]any{"accounts": s.Accounts()})
		})
		route("PUT /accounts", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
			var a Account
			if !read(w, r, &a) {
				return
			}
			out, err := s.SaveAccount(a)
			if err != nil {
				fail(w, 400, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "account": out})
		})
		route("DELETE /accounts/{email}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
			if err := s.DeleteAccount(r.PathValue("email")); err != nil {
				fail(w, 400, err)
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true})
		})
		return
	}

	route("POST /notify", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		var req struct {
			Notification
			Realert bool `json:"realert"`
		}
		// Buttons take custom replies unless the agent says otherwise.
		req.AllowCustom = true
		if !read(w, r, &req) {
			return
		}
		if b, ok := s.boardID(req.Dashboard); ok && !p.CanUseBoard(b) {
			fail(w, 403, errNoBoard)
			return
		}
		if req.Key != "" {
			// A key can't be used to take over a card this login may not change.
			if old, ok := s.byKey(req.Dashboard, req.Key); ok && !p.CanChange(&old) {
				fail(w, 403, errNoChange)
				return
			}
		}
		req.Inbox = "" // Handoffs go through /handoff.
		n, created, err := s.Notify(c, req.Dashboard, req.Notification, req.Realert)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "created": created, "card": n.Card()})
	})
	route("PATCH /cards/{id}", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		n, ok := card(w, r, p)
		if !ok {
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			fail(w, 413, errTooBig)
			return
		}
		if !p.CanChange(&n) {
			fail(w, 403, errNoChange)
			return
		}
		var probe struct {
			Dashboard *string `json:"dashboard"`
		}
		_ = json.Unmarshal(raw, &probe)
		if probe.Dashboard != nil {
			if b, ok := s.boardID(*probe.Dashboard); ok && !p.CanUseBoard(b) {
				fail(w, 403, errNoBoard)
				return
			}
		}
		out, err := s.Update(c, n.ID, raw, r.URL.Query().Get("realert") == "1")
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "card": out.Card()})
	})
	route("POST /cards/{id}/reply", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if _, ok := card(w, r, p); !ok {
			return
		}
		var req struct {
			Text    string `json:"text"`
			Handled bool   `json:"handled"`
		}
		if !read(w, r, &req) {
			return
		}
		n, err := s.AgentReply(c, r.PathValue("id"), req.Text, req.Handled)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "card": n.Card()})
	})
	route("POST /cards/{id}/ack", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if _, ok := card(w, r, p); !ok {
			return
		}
		var req struct {
			Entries []string `json:"entries"`
		}
		if !read(w, r, &req) {
			return
		}
		count, err := s.Acknowledge(c, r.PathValue("id"), req.Entries)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "acknowledged": count})
	})
	route("POST /handoff", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		var req Notification
		req.AllowCustom = true
		if !read(w, r, &req) {
			return
		}
		if req.Key != "" {
			if old, ok := s.byKey(HandoffBoard, req.Key); ok && !p.CanChange(&old) {
				fail(w, 403, errNoChange)
				return
			}
		}
		n, created, in, err := s.Handoff(c, req)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "created": created, "card": n.Card(), "inbox": in})
	})
	route("GET /pending", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		all := r.URL.Query().Get("all") == "1"
		list := []Pending{}
		for _, x := range s.Pending(c, all) {
			if n, ok := s.Get(x.Notification); ok && p.CanSee(&n) {
				list = append(list, x)
			}
		}
		writeJSON(w, 200, map[string]any{"pending": list})
	})
	route("GET /cards/{id}/wait", func(w http.ResponseWriter, r *http.Request, c Caller, p Perm) {
		if _, ok := card(w, r, p); !ok {
			return
		}
		q := r.URL.Query()
		after := s.now()
		if v := q.Get("after"); v != "" {
			t, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				fail(w, 400, errBadTime)
				return
			}
			after = t
		}
		secs, _ := strconv.Atoi(q.Get("timeout"))
		if secs <= 0 || secs > 120 {
			secs = 50
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Duration(secs)*time.Second)
		defer cancel()
		n, fresh, err := s.Wait(ctx, r.PathValue("id"), after)
		if err != nil {
			fail(w, 404, err)
			return
		}
		if fresh == nil {
			fresh = []Entry{}
		}
		writeJSON(w, 200, map[string]any{"ok": true, "replied": len(fresh) > 0, "replies": fresh, "card": n.Card()})
	})
}

type constErr string

func (e constErr) Error() string { return string(e) }

const (
	errBadTime constErr = "times must be RFC 3339, such as 2026-12-07T09:00:00Z"
	errTooBig  constErr = "too big"
)

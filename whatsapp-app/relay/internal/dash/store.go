package dash

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Caller is who is asking: the user in the app, or an agent through the MCP server.
type Caller struct {
	Email string
	Name  string // How an agent is shown, such as "Claude (work)". Empty for the user.
	Agent bool
}

// Hooks lets the relay hear about things the store does, such as a new card to push to phones.
type Hooks struct {
	// Alert is called after a card is created, or updated with realert set, unless it is silent.
	Alert func(n Notification, board Dashboard)
}

// Store holds everything in one folder: meta.json for boards, sounds and styles; one file per card in
// cards/; and pictures and sounds in media/. All cards are kept in memory, as there are at most a few
// thousand.
type Store struct {
	dir     string
	publish func(any)
	hooks   Hooks
	now     func() time.Time

	mu      sync.Mutex
	meta    meta
	cards   map[string]*Notification
	waiters map[string][]chan struct{}

	connectorURL string
	ships        *Shipments // Set when the relay is told which shop to read.
}

// SetConnectorURL records the MCP connector's public address, for the app's connect-an-agent prompt.
func (s *Store) SetConnectorURL(u string) {
	s.mu.Lock()
	s.connectorURL = u
	s.mu.Unlock()
}

type meta struct {
	Dashboards []Dashboard `json:"dashboards"`
	Sounds     []Sound     `json:"sounds"`
	Styles     []Style     `json:"styles"`
	Inboxes    []Inbox     `json:"inboxes"`
	Accounts   []Account   `json:"accounts"`
}

// Boards is the whole board list as clients see it, built-ins included.
type Boards struct {
	Type       string      `json:"type"`
	Op         string      `json:"op"`
	Dashboards []Dashboard `json:"dashboards"`
	Sounds     []Sound     `json:"sounds"`
	Styles     []Style     `json:"styles"`
	Inboxes    []Inbox     `json:"inboxes"`
	// Accounts is sent only to the app; agents never see other logins' rights.
	Accounts []Account `json:"accounts,omitempty"`
	// ConnectorURL is where agents add the dashboards connector, if the relay was told.
	ConnectorURL string `json:"connector_url,omitempty"`
}

// Open loads the store from dir, creating it if needed. publish sends events to every open app.
func Open(dir string, publish func(any), hooks Hooks) (*Store, error) {
	s := &Store{dir: dir, publish: publish, hooks: hooks, now: time.Now, cards: map[string]*Notification{}, waiters: map[string][]chan struct{}{}}
	for _, sub := range []string{"", "cards", "media"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return nil, err
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	switch {
	case err == nil:
		if err := json.Unmarshal(raw, &s.meta); err != nil {
			return nil, fmt.Errorf("dashboards meta.json is damaged: %w", err)
		}
	case errors.Is(err, os.ErrNotExist):
		now := s.now()
		s.meta.Dashboards = []Dashboard{{ID: "general", Name: "General", Color: "#3b7ddd", Icon: "🔔", CreatedAt: now, UpdatedAt: now}}
		if err := s.saveMetaLocked(); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "cards"))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "cards", e.Name()))
		if err != nil {
			return nil, err
		}
		var n Notification
		if err := json.Unmarshal(raw, &n); err != nil || n.ID == "" {
			// One damaged card shouldn't stop the dashboards. It is left on disk to look at.
			continue
		}
		s.cards[n.ID] = &n
	}
	s.prune()
	return s, nil
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func writeAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) saveMetaLocked() error {
	return writeAtomic(filepath.Join(s.dir, "meta.json"), s.meta)
}

func (s *Store) saveCardLocked(n *Notification) error {
	return writeAtomic(filepath.Join(s.dir, "cards", n.ID+".json"), n)
}

func (s *Store) emit(v any) {
	if s.publish != nil {
		s.publish(v)
	}
}

func (s *Store) boardsLocked() Boards {
	b := Boards{Type: "dash", Op: "boards", Dashboards: append([]Dashboard{}, s.meta.Dashboards...)}
	sort.SliceStable(b.Dashboards, func(i, j int) bool { return b.Dashboards[i].Order < b.Dashboards[j].Order })
	b.Sounds = append(append([]Sound{}, BuiltInSounds...), s.meta.Sounds...)
	b.Styles = append(append([]Style{}, BuiltInStyles...), s.meta.Styles...)
	b.Inboxes = append([]Inbox{}, s.meta.Inboxes...)
	b.Accounts = append([]Account{}, s.meta.Accounts...)
	b.ConnectorURL = s.connectorURL
	return b
}

// Boards returns the dashboards, sounds and styles.
func (s *Store) Boards() Boards {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.boardsLocked()
}

func (s *Store) emitBoardsLocked() { s.emit(s.boardsLocked()) }

func (s *Store) emitCardLocked(n *Notification) {
	s.emit(map[string]any{"type": "dash", "op": "card", "card": n.Card()})
	for _, ch := range s.waiters[n.ID] {
		close(ch)
	}
	delete(s.waiters, n.ID)
}

// findBoardLocked accepts an ID or a name, ignoring case.
func (s *Store) findBoardLocked(ref string) *Dashboard {
	ref = strings.TrimSpace(ref)
	for i := range s.meta.Dashboards {
		if s.meta.Dashboards[i].ID == strings.ToLower(ref) {
			return &s.meta.Dashboards[i]
		}
	}
	for i := range s.meta.Dashboards {
		if strings.EqualFold(s.meta.Dashboards[i].Name, oneLine(ref)) {
			return &s.meta.Dashboards[i]
		}
	}
	return nil
}

func (s *Store) knownSoundLocked(id string) bool {
	if id == "" {
		return true
	}
	for _, x := range BuiltInSounds {
		if x.ID == id {
			return true
		}
	}
	for _, x := range s.meta.Sounds {
		if x.ID == id {
			return true
		}
	}
	return false
}

func (s *Store) knownStyleLocked(id string) bool {
	if id == "" {
		return true
	}
	for _, x := range BuiltInStyles {
		if x.ID == id {
			return true
		}
	}
	for _, x := range s.meta.Styles {
		if x.ID == id {
			return true
		}
	}
	return false
}

// BoardSpec is what can be set on a dashboard. Nil fields are left as they are.
type BoardSpec struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Color       *string `json:"color"`
	Icon        *string `json:"icon"`
	Sound       *string `json:"sound"`
	Style       *string `json:"style"`
	Order       *int    `json:"order"`
	Muted       *bool   `json:"muted"`
}

// Palette gives new boards distinct colours when the caller doesn't choose one.
var Palette = []string{"#3b7ddd", "#2f9e6e", "#f76b15", "#8a6fd1", "#e5484d", "#0d9488", "#d6409f", "#e0a100", "#5b5bd6", "#71717a"}

func (s *Store) applyBoardLocked(d *Dashboard, spec BoardSpec) error {
	if spec.Name != nil {
		name := oneLine(*spec.Name)
		if name == "" || len([]rune(name)) > 40 {
			return errors.New("a dashboard name needs 1 to 40 characters")
		}
		for _, other := range s.meta.Dashboards {
			if other.ID != d.ID && strings.EqualFold(other.Name, name) {
				return fmt.Errorf("there is already a dashboard called %s", other.Name)
			}
		}
		d.Name = name
	}
	if spec.Description != nil {
		d.Description = oneLine(*spec.Description)
		if err := checkLen("description", d.Description, maxDescription); err != nil {
			return err
		}
	}
	if spec.Color != nil {
		if !colorRe.MatchString(*spec.Color) {
			return errors.New("color must look like #3b7ddd")
		}
		d.Color = strings.ToLower(*spec.Color)
	}
	if spec.Icon != nil {
		if err := checkIcon(*spec.Icon); err != nil {
			return err
		}
		d.Icon = iconFor(oneLine(*spec.Icon))
	}
	if spec.Sound != nil {
		if !s.knownSoundLocked(*spec.Sound) {
			return fmt.Errorf("there is no sound %q; list_sounds shows them", *spec.Sound)
		}
		d.Sound = *spec.Sound
	}
	if spec.Style != nil {
		if !s.knownStyleLocked(*spec.Style) {
			return fmt.Errorf("there is no style %q; list_styles shows them", *spec.Style)
		}
		d.Style = *spec.Style
	}
	if spec.Order != nil {
		d.Order = *spec.Order
	}
	if spec.Muted != nil {
		d.Muted = *spec.Muted
	}
	return nil
}

// CreateDashboard adds a board. A board with the same name already existing is an error, so agents reuse it.
func (s *Store) CreateDashboard(c Caller, spec BoardSpec) (Dashboard, error) {
	if spec.Name == nil {
		return Dashboard{}, errors.New("a dashboard needs a name")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.meta.Dashboards) >= maxDashboards {
		return Dashboard{}, errors.New("too many dashboards")
	}
	now := s.now()
	d := Dashboard{CreatedBy: c.Email, CreatedAt: now, UpdatedAt: now, Order: len(s.meta.Dashboards)}
	for _, x := range s.meta.Dashboards {
		if x.Order >= d.Order {
			d.Order = x.Order + 1
		}
	}
	d.Color = Palette[len(s.meta.Dashboards)%len(Palette)]
	if err := s.applyBoardLocked(&d, spec); err != nil {
		return Dashboard{}, err
	}
	base := slug(d.Name)
	if base == "" {
		base = "board"
	}
	d.ID = base
	for i := 2; s.findBoardLocked(d.ID) != nil && s.findBoardLocked(d.ID).ID == d.ID; i++ {
		d.ID = fmt.Sprintf("%s-%d", base, i)
	}
	s.meta.Dashboards = append(s.meta.Dashboards, d)
	if err := s.saveMetaLocked(); err != nil {
		s.meta.Dashboards = s.meta.Dashboards[:len(s.meta.Dashboards)-1]
		return Dashboard{}, err
	}
	s.emitBoardsLocked()
	return d, nil
}

// UpdateDashboard changes a board.
func (s *Store) UpdateDashboard(ref string, spec BoardSpec) (Dashboard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.findBoardLocked(ref)
	if d == nil {
		return Dashboard{}, fmt.Errorf("there is no dashboard %q", ref)
	}
	before := *d
	if err := s.applyBoardLocked(d, spec); err != nil {
		*d = before
		return Dashboard{}, err
	}
	d.UpdatedAt = s.now()
	if err := s.saveMetaLocked(); err != nil {
		*d = before
		return Dashboard{}, err
	}
	s.emitBoardsLocked()
	return *d, nil
}

// DeleteDashboard removes a board. Its cards move to moveTo if given, and are deleted otherwise.
func (s *Store) DeleteDashboard(ref, moveTo string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.findBoardLocked(ref)
	if d == nil {
		return 0, fmt.Errorf("there is no dashboard %q", ref)
	}
	id := d.ID
	target := ""
	if moveTo != "" {
		t := s.findBoardLocked(moveTo)
		if t == nil || t.ID == id {
			return 0, fmt.Errorf("can't move cards to %q", moveTo)
		}
		target = t.ID
	}
	kept := s.meta.Dashboards[:0:0]
	for _, x := range s.meta.Dashboards {
		if x.ID != id {
			kept = append(kept, x)
		}
	}
	s.meta.Dashboards = kept
	if err := s.saveMetaLocked(); err != nil {
		return 0, err
	}
	count := 0
	for _, n := range s.cards {
		if n.Dashboard != id {
			continue
		}
		count++
		if target != "" {
			n.Dashboard = target
			n.UpdatedAt = s.now()
			_ = s.saveCardLocked(n)
			s.emitCardLocked(n)
		} else {
			s.removeCardLocked(n.ID)
		}
	}
	s.emitBoardsLocked()
	return count, nil
}

func (s *Store) removeCardLocked(id string) {
	delete(s.cards, id)
	_ = os.Remove(filepath.Join(s.dir, "cards", id+".json"))
	s.emit(map[string]any{"type": "dash", "op": "removed", "id": id})
	for _, ch := range s.waiters[id] {
		close(ch)
	}
	delete(s.waiters, id)
}

func (s *Store) checkMediaLocked(n *Notification) error {
	for _, im := range n.Images {
		m, err := s.mediaInfo(im.Media)
		if err != nil || !strings.HasPrefix(m.Type, "image/") {
			return fmt.Errorf("image %q hasn't been uploaded", im.Media)
		}
	}
	if !s.knownSoundLocked(n.Sound) {
		return fmt.Errorf("there is no sound %q; list_sounds shows them", n.Sound)
	}
	if !s.knownStyleLocked(n.Style) {
		return fmt.Errorf("there is no style %q; list_styles shows them", n.Style)
	}
	return nil
}

// Notify posts a card. If the agent gave a key and a card on that board already has it, that card is
// updated instead, keeping its replies and status, and the result says so.
func (s *Store) Notify(c Caller, board string, n Notification, realert bool) (Notification, bool, error) {
	if err := n.clean(); err != nil {
		return Notification{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.findBoardLocked(board)
	if d == nil {
		return Notification{}, false, fmt.Errorf("there is no dashboard %q; list_dashboards shows them, or create one", board)
	}
	if err := s.checkMediaLocked(&n); err != nil {
		return Notification{}, false, err
	}
	if n.Inbox != "" {
		in := s.findInboxLocked(n.Inbox)
		if in == nil {
			return Notification{}, false, fmt.Errorf("there is no inbox %q; list_inboxes shows them", n.Inbox)
		}
		n.Inbox = in.ID
	}
	now := s.now()
	if n.Key != "" {
		for _, old := range s.cards {
			if old.Dashboard == d.ID && old.Key == n.Key {
				keep := *old
				n.ID, n.Dashboard, n.Thread, n.CreatedAt = keep.ID, keep.Dashboard, keep.Thread, keep.CreatedAt
				n.Status, n.SnoozeUntil, n.SeenAt, n.ResolvedAt, n.ResolvedBy = keep.Status, keep.SnoozeUntil, keep.SeenAt, keep.ResolvedAt, keep.ResolvedBy
				n.Agent, n.AgentName = c.Email, c.Name
				n.UpdatedAt = now
				if realert {
					n.SeenAt = nil
				}
				*old = n
				if err := s.saveCardLocked(old); err != nil {
					*old = keep
					return Notification{}, false, err
				}
				s.emitCardLocked(old)
				if realert {
					s.alertLocked(*old, *d)
				}
				return *old, false, nil
			}
		}
	}
	if len(s.cards) >= maxNotifications {
		return Notification{}, false, errors.New("the dashboards are full; delete or resolve some old notifications")
	}
	n.ID = newID("n_")
	n.Dashboard = d.ID
	n.Status = "open"
	n.Agent, n.AgentName = c.Email, c.Name
	n.Thread = nil
	n.CreatedAt, n.UpdatedAt = now, now
	n.SeenAt, n.ResolvedAt, n.ResolvedBy, n.SnoozeUntil = nil, nil, "", nil
	stored := n
	if err := s.saveCardLocked(&stored); err != nil {
		return Notification{}, false, err
	}
	s.cards[stored.ID] = &stored
	s.emitCardLocked(&stored)
	s.alertLocked(stored, *d)
	return stored, true, nil
}

func (s *Store) alertLocked(n Notification, d Dashboard) {
	if n.Silent || d.Muted {
		return
	}
	// Open apps show a notification and play the card's sound; the hook reaches phones.
	s.emit(map[string]any{"type": "dash", "op": "alert", "card": n.Card(), "board": d})
	if s.hooks.Alert != nil {
		go s.hooks.Alert(n, d)
	}
}

// Update replaces the parts of a card present in patch, a JSON object with the same names as Notification.
// What can't change: ID, who posted it, when, and its replies.
func (s *Store) Update(c Caller, id string, patch json.RawMessage, realert bool) (Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.cards[id]
	if !ok {
		return Notification{}, fmt.Errorf("there is no notification %s", id)
	}
	next := *old
	// Slices are replaced, not merged, so start each one fresh when the patch has it.
	next.Fields, next.Tags, next.Sections, next.Images, next.Buttons = append([]Field{}, old.Fields...),
		append([]string{}, old.Tags...), append([]Section{}, old.Sections...), append([]Image{}, old.Images...), append([]Button{}, old.Buttons...)
	if old.Email != nil {
		e := *old.Email
		next.Email = &e
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(patch, &probe); err != nil {
		return Notification{}, errors.New("bad update")
	}
	for _, k := range []string{"fields", "tags", "sections", "images", "buttons"} {
		if _, ok := probe[k]; ok {
			switch k {
			case "fields":
				next.Fields = nil
			case "tags":
				next.Tags = nil
			case "sections":
				next.Sections = nil
			case "images":
				next.Images = nil
			case "buttons":
				next.Buttons = nil
			}
		}
	}
	if _, ok := probe["email"]; ok {
		next.Email = nil
	}
	if err := json.Unmarshal(patch, &next); err != nil {
		return Notification{}, errors.New("bad update")
	}
	next.ID, next.Agent, next.AgentName, next.CreatedAt, next.Thread = old.ID, old.Agent, old.AgentName, old.CreatedAt, old.Thread
	next.SeenAt, next.ResolvedAt, next.ResolvedBy = old.SeenAt, old.ResolvedAt, old.ResolvedBy
	next.Status, next.SnoozeUntil = old.Status, old.SnoozeUntil
	next.Inbox = old.Inbox
	if next.Dashboard != old.Dashboard {
		d := s.findBoardLocked(next.Dashboard)
		if d == nil {
			return Notification{}, fmt.Errorf("there is no dashboard %q", next.Dashboard)
		}
		next.Dashboard = d.ID
	}
	if err := next.clean(); err != nil {
		return Notification{}, err
	}
	if err := s.checkMediaLocked(&next); err != nil {
		return Notification{}, err
	}
	next.UpdatedAt = s.now()
	if realert {
		next.SeenAt = nil
	}
	if err := s.saveCardLocked(&next); err != nil {
		return Notification{}, err
	}
	*old = next
	s.emitCardLocked(old)
	if realert {
		if d := s.findBoardLocked(old.Dashboard); d != nil {
			s.alertLocked(*old, *d)
		}
	}
	return *old, nil
}

// SetStatus resolves, dismisses, snoozes or reopens a card.
func (s *Store) SetStatus(c Caller, id, status string, until *time.Time, note string) (Notification, error) {
	if !oneOf(status, Statuses) {
		return Notification{}, fmt.Errorf("status must be one of %s", strings.Join(Statuses, ", "))
	}
	if status == "snoozed" && (until == nil || !until.After(s.now())) {
		return Notification{}, errors.New("snoozing needs a time in the future")
	}
	note = tidy(note)
	if err := checkLen("note", note, maxReply); err != nil {
		return Notification{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.cards[id]
	if !ok {
		return Notification{}, fmt.Errorf("there is no notification %s", id)
	}
	before := *n
	now := s.now()
	n.Status = status
	n.SnoozeUntil = nil
	n.ResolvedAt, n.ResolvedBy = nil, ""
	switch status {
	case "snoozed":
		t := *until
		n.SnoozeUntil = &t
	case "done", "dismissed":
		n.ResolvedAt, n.ResolvedBy = &now, c.Email
	}
	if note != "" {
		s.appendLocked(n, c, Entry{Text: note})
	}
	n.UpdatedAt = now
	if err := s.saveCardLocked(n); err != nil {
		*n = before
		return Notification{}, err
	}
	s.emitCardLocked(n)
	return *n, nil
}

func (s *Store) appendLocked(n *Notification, c Caller, e Entry) Entry {
	e.ID = newID("e_")
	e.At = s.now()
	e.By, e.Name = c.Email, c.Name
	e.From = "user"
	if c.Agent {
		e.From = "agent"
	}
	n.Thread = append(n.Thread, e)
	if len(n.Thread) > maxThread {
		n.Thread = n.Thread[len(n.Thread)-maxThread:]
	}
	return e
}

// Respond records the user pressing a button or writing a custom reply.
func (s *Store) Respond(c Caller, id, button, text string) (Notification, Entry, error) {
	text = tidy(text)
	if err := checkLen("reply", text, maxReply); err != nil {
		return Notification{}, Entry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.cards[id]
	if !ok {
		return Notification{}, Entry{}, fmt.Errorf("there is no notification %s", id)
	}
	before := *n
	before.Thread = append([]Entry{}, n.Thread...)
	e := Entry{Text: text}
	resolve := false
	if button != "" {
		var b *Button
		for i := range n.Buttons {
			if n.Buttons[i].ID == button {
				b = &n.Buttons[i]
			}
		}
		if b == nil {
			return Notification{}, Entry{}, errors.New("that button isn't on this notification")
		}
		e.Button, e.Label = b.ID, b.Label
		if e.Text == "" {
			e.Text = b.Reply
		}
		resolve = b.Resolve
	} else if text == "" {
		return Notification{}, Entry{}, errors.New("write a reply or press a button")
	} else if !n.AllowCustom && !c.Agent {
		return Notification{}, Entry{}, errors.New("this notification only takes its buttons")
	}
	e = s.appendLocked(n, c, e)
	now := s.now()
	if n.SeenAt == nil {
		n.SeenAt = &now
	}
	if resolve {
		n.Status, n.SnoozeUntil, n.ResolvedAt, n.ResolvedBy = "done", nil, &now, c.Email
	}
	n.UpdatedAt = now
	if err := s.saveCardLocked(n); err != nil {
		*n = before
		return Notification{}, Entry{}, err
	}
	s.emitCardLocked(n)
	return *n, e, nil
}

// AgentReply adds an agent's message to a card and marks the user's replies so far as dealt with, if asked.
func (s *Store) AgentReply(c Caller, id, text string, handled bool) (Notification, error) {
	text = tidy(text)
	if err := checkLen("reply", text, maxReply); err != nil {
		return Notification{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.cards[id]
	if !ok {
		return Notification{}, fmt.Errorf("there is no notification %s", id)
	}
	before := *n
	before.Thread = append([]Entry{}, n.Thread...)
	if handled {
		s.markHandledLocked(n, c, nil)
	}
	if text != "" {
		s.appendLocked(n, c, Entry{Text: text})
	}
	n.UpdatedAt = s.now()
	if err := s.saveCardLocked(n); err != nil {
		*n = before
		return Notification{}, err
	}
	s.emitCardLocked(n)
	return *n, nil
}

func (s *Store) markHandledLocked(n *Notification, c Caller, only map[string]bool) int {
	now := s.now()
	count := 0
	for i := range n.Thread {
		e := &n.Thread[i]
		if e.From == "user" && e.HandledAt == nil && (only == nil || only[e.ID]) {
			e.HandledAt, e.HandledBy = &now, c.Email
			count++
		}
	}
	return count
}

// Acknowledge marks the user's replies as dealt with, so they stop showing as pending. entries limits it
// to those replies; empty means all of this card's.
func (s *Store) Acknowledge(c Caller, id string, entries []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.cards[id]
	if !ok {
		return 0, fmt.Errorf("there is no notification %s", id)
	}
	var only map[string]bool
	if len(entries) > 0 {
		only = map[string]bool{}
		for _, e := range entries {
			only[e] = true
		}
	}
	before := append([]Entry{}, n.Thread...)
	count := s.markHandledLocked(n, c, only)
	if count == 0 {
		return 0, nil
	}
	if err := s.saveCardLocked(n); err != nil {
		n.Thread = before
		return 0, err
	}
	s.emitCardLocked(n)
	return count, nil
}

// MarkSeen notes that the user has looked at a card.
func (s *Store) MarkSeen(ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, id := range ids {
		if n, ok := s.cards[id]; ok && n.SeenAt == nil {
			n.SeenAt = &now
			if s.saveCardLocked(n) == nil {
				s.emitCardLocked(n)
			}
		}
	}
}

// Delete removes a card for good.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.cards[id]; !ok {
		return fmt.Errorf("there is no notification %s", id)
	}
	s.removeCardLocked(id)
	return nil
}

// Get returns one card in full.
func (s *Store) Get(id string) (Notification, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.cards[id]
	if !ok {
		return Notification{}, false
	}
	return *n, true
}

// Filter narrows List.
type Filter struct {
	Dashboard string    `json:"dashboard"`
	Status    string    `json:"status"` // open (default), resolved, snoozed or all
	Agent     string    `json:"agent"`  // Only cards this email posted.
	Since     time.Time `json:"since"`
	Query     string    `json:"query"`
	Inbox     string    `json:"inbox"` // Only handoffs to this inbox.
	Limit     int       `json:"limit"`
}

// List returns cards newest first, without email text.
func (s *Store) List(f Filter) ([]Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	board := ""
	if f.Dashboard != "" {
		d := s.findBoardLocked(f.Dashboard)
		if d == nil {
			return nil, fmt.Errorf("there is no dashboard %q", f.Dashboard)
		}
		board = d.ID
	}
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}
	if f.Inbox != "" {
		in := s.findInboxLocked(f.Inbox)
		if in == nil {
			return nil, fmt.Errorf("there is no inbox %q", f.Inbox)
		}
		f.Inbox = in.ID
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	now := s.now()
	var out []Notification
	for _, n := range s.cards {
		if board != "" && n.Dashboard != board {
			continue
		}
		if f.Inbox != "" && n.Inbox != f.Inbox {
			continue
		}
		if f.Agent != "" && !strings.EqualFold(n.Agent, f.Agent) {
			continue
		}
		if !f.Since.IsZero() && n.UpdatedAt.Before(f.Since) {
			continue
		}
		switch f.Status {
		case "", "open":
			if !n.IsOpen(now) {
				continue
			}
		case "resolved":
			if n.Status != "done" && n.Status != "dismissed" {
				continue
			}
		case "snoozed":
			if n.Status != "snoozed" || n.IsOpen(now) {
				continue
			}
		case "all":
		default:
			return nil, errors.New("status must be open, resolved, snoozed or all")
		}
		if q != "" && !matches(n, q) {
			continue
		}
		out = append(out, n.Card())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	if len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func matches(n *Notification, q string) bool {
	hay := []string{n.Title, n.Subtitle, n.Summary, n.Key, strings.Join(n.Tags, " ")}
	for _, f := range n.Fields {
		hay = append(hay, f.Label, f.Value)
	}
	if n.Email != nil {
		hay = append(hay, n.Email.From, n.Email.Subject, n.Email.Body)
	}
	return strings.Contains(strings.ToLower(strings.Join(hay, "\n")), q)
}

// Pending is a reply from the user an agent hasn't dealt with yet.
type Pending struct {
	Notification string    `json:"notification"`
	Dashboard    string    `json:"dashboard"`
	Title        string    `json:"title"`
	Key          string    `json:"key,omitempty"`
	Entry        Entry     `json:"reply"`
	PostedBy     string    `json:"posted_by"`
	At           time.Time `json:"at"`
}

// Pending lists the user's replies not yet marked as dealt with, oldest first. With all false, only replies
// on cards this agent posted.
func (s *Store) Pending(c Caller, all bool) []Pending {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Pending
	for _, n := range s.cards {
		if !all && !strings.EqualFold(n.Agent, c.Email) {
			continue
		}
		for _, e := range n.Thread {
			if e.From == "user" && e.HandledAt == nil {
				out = append(out, Pending{Notification: n.ID, Dashboard: n.Dashboard, Title: n.Title, Key: n.Key, Entry: e, PostedBy: n.Agent, At: e.At})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// Wait blocks until the user replies to a card after the given time, the card goes, or ctx ends.
func (s *Store) Wait(ctx context.Context, id string, after time.Time) (Notification, []Entry, error) {
	for {
		s.mu.Lock()
		n, ok := s.cards[id]
		if !ok {
			s.mu.Unlock()
			return Notification{}, nil, fmt.Errorf("there is no notification %s", id)
		}
		var fresh []Entry
		for _, e := range n.Thread {
			if e.From == "user" && e.At.After(after) {
				fresh = append(fresh, e)
			}
		}
		if len(fresh) > 0 {
			out := *n
			s.mu.Unlock()
			return out, fresh, nil
		}
		ch := make(chan struct{})
		s.waiters[id] = append(s.waiters[id], ch)
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			s.mu.Lock()
			list := s.waiters[id]
			for i, x := range list {
				if x == ch {
					s.waiters[id] = append(list[:i], list[i+1:]...)
					break
				}
			}
			out := *n
			s.mu.Unlock()
			return out, nil, nil
		case <-ch:
		}
	}
}

// SoundSpec adds an uploaded sound.
func (s *Store) AddSound(c Caller, name, media string) (Sound, error) {
	name = oneLine(name)
	if name == "" || len([]rune(name)) > 40 {
		return Sound{}, errors.New("a sound name needs 1 to 40 characters")
	}
	m, err := s.mediaInfo(media)
	if err != nil || !strings.HasPrefix(m.Type, "audio/") {
		return Sound{}, errors.New("that sound file hasn't been uploaded")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.meta.Sounds) >= maxSounds {
		return Sound{}, errors.New("too many sounds")
	}
	id := slug(name)
	if id == "" {
		id = "sound"
	}
	base := id
	for i := 2; s.knownSoundLocked(id); i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	for _, x := range s.meta.Sounds {
		if strings.EqualFold(x.Name, name) {
			return Sound{}, fmt.Errorf("there is already a sound called %s", x.Name)
		}
	}
	snd := Sound{ID: id, Name: name, Media: media, CreatedBy: c.Email, CreatedAt: s.now()}
	s.meta.Sounds = append(s.meta.Sounds, snd)
	if err := s.saveMetaLocked(); err != nil {
		s.meta.Sounds = s.meta.Sounds[:len(s.meta.Sounds)-1]
		return Sound{}, err
	}
	s.emitBoardsLocked()
	return snd, nil
}

// DeleteSound removes an uploaded sound. Boards and cards using it fall back to their default.
func (s *Store) DeleteSound(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.meta.Sounds {
		if x.ID == id {
			s.meta.Sounds = append(s.meta.Sounds[:i], s.meta.Sounds[i+1:]...)
			for j := range s.meta.Dashboards {
				if s.meta.Dashboards[j].Sound == id {
					s.meta.Dashboards[j].Sound = ""
				}
			}
			if err := s.saveMetaLocked(); err != nil {
				return err
			}
			s.emitBoardsLocked()
			return nil
		}
	}
	return fmt.Errorf("there is no uploaded sound %q", id)
}

// SaveStyle adds or replaces a custom style, matched by name.
func (s *Store) SaveStyle(c Caller, st Style) (Style, error) {
	st.Name = oneLine(st.Name)
	if st.Name == "" || len([]rune(st.Name)) > 40 {
		return Style{}, errors.New("a style name needs 1 to 40 characters")
	}
	for _, col := range []string{st.Accent, st.Background} {
		if col != "" && !colorRe.MatchString(col) {
			return Style{}, errors.New("colours must look like #3b7ddd")
		}
	}
	if err := checkIcon(st.Icon); err != nil {
		return Style{}, err
	}
	st.Icon = iconFor(st.Icon)
	if !oneOf(st.Effect, Effects) {
		return Style{}, errors.New("effect must be none, pulse, glow or shake")
	}
	st.BuiltIn = false
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range BuiltInStyles {
		if strings.EqualFold(b.Name, st.Name) || b.ID == slug(st.Name) {
			return Style{}, fmt.Errorf("%s is a built-in style; choose another name", b.Name)
		}
	}
	for i, x := range s.meta.Styles {
		if strings.EqualFold(x.Name, st.Name) {
			st.ID, st.CreatedBy, st.CreatedAt = x.ID, x.CreatedBy, x.CreatedAt
			s.meta.Styles[i] = st
			if err := s.saveMetaLocked(); err != nil {
				return Style{}, err
			}
			s.emitBoardsLocked()
			return st, nil
		}
	}
	if len(s.meta.Styles) >= maxStyles {
		return Style{}, errors.New("too many styles")
	}
	st.ID = slug(st.Name)
	if st.ID == "" {
		st.ID = "style"
	}
	base := st.ID
	for i := 2; s.knownStyleLocked(st.ID); i++ {
		st.ID = fmt.Sprintf("%s-%d", base, i)
	}
	st.CreatedBy, st.CreatedAt = c.Email, s.now()
	s.meta.Styles = append(s.meta.Styles, st)
	if err := s.saveMetaLocked(); err != nil {
		s.meta.Styles = s.meta.Styles[:len(s.meta.Styles)-1]
		return Style{}, err
	}
	s.emitBoardsLocked()
	return st, nil
}

// DeleteStyle removes a custom style.
func (s *Store) DeleteStyle(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.meta.Styles {
		if x.ID == id {
			s.meta.Styles = append(s.meta.Styles[:i], s.meta.Styles[i+1:]...)
			for j := range s.meta.Dashboards {
				if s.meta.Dashboards[j].Style == id {
					s.meta.Dashboards[j].Style = ""
				}
			}
			if err := s.saveMetaLocked(); err != nil {
				return err
			}
			s.emitBoardsLocked()
			return nil
		}
	}
	return fmt.Errorf("there is no custom style %q", id)
}

// Media is a stored picture or sound.
type Media struct {
	ID      string    `json:"id"`
	Type    string    `json:"type"`
	Name    string    `json:"name,omitempty"`
	Size    int       `json:"size"`
	Created time.Time `json:"created"`
}

const (
	maxImageBytes = 8 << 20
	maxAudioBytes = 2 << 20
)

var imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}
var audioTypes = map[string]bool{"audio/mpeg": true, "audio/ogg": true, "audio/wav": true, "audio/wave": true, "audio/webm": true, "audio/mp4": true, "application/ogg": true}

// SaveMedia stores a picture or sound. The type is taken from the bytes, not the caller, so nothing else
// can be stored or served.
func (s *Store) SaveMedia(name string, declared string, data []byte) (Media, error) {
	sniffed := strings.TrimSpace(strings.SplitN(http.DetectContentType(data), ";", 2)[0])
	declared = strings.ToLower(strings.TrimSpace(strings.SplitN(declared, ";", 2)[0]))
	kind := ""
	switch {
	case imageTypes[sniffed]:
		kind = sniffed
	case audioTypes[sniffed]:
		kind = sniffed
		if kind == "application/ogg" || kind == "audio/wave" {
			kind = map[string]string{"application/ogg": "audio/ogg", "audio/wave": "audio/wav"}[kind]
		}
	case sniffed == "application/octet-stream" && looksLikeAudio(data) != "":
		kind = looksLikeAudio(data)
		if audioTypes[declared] {
			kind = declared
		}
	}
	if kind == "" {
		return Media{}, errors.New("only PNG, JPEG, GIF and WebP pictures, and MP3, OGG, WAV, WebM and M4A sounds, can be stored")
	}
	limit := maxImageBytes
	if strings.HasPrefix(kind, "audio/") {
		limit = maxAudioBytes
	}
	if len(data) == 0 || len(data) > limit {
		return Media{}, fmt.Errorf("that file is too big (at most %d MB)", limit>>20)
	}
	sum := sha256.Sum256(data)
	m := Media{ID: "m_" + hex.EncodeToString(sum[:12]), Type: kind, Name: oneLine(name), Size: len(data), Created: s.now()}
	if len([]rune(m.Name)) > 120 {
		m.Name = string([]rune(m.Name)[:120])
	}
	path := filepath.Join(s.dir, "media", m.ID)
	if _, err := os.Stat(path); err == nil {
		// Already stored: freshen it so pruning doesn't take it before the card that uses it arrives.
		now := s.now()
		_ = os.Chtimes(path, now, now)
	} else {
		if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
			return Media{}, err
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			return Media{}, err
		}
	}
	if err := writeAtomic(path+".json", m); err != nil {
		return Media{}, err
	}
	return m, nil
}

// looksLikeAudio spots an MP3 frame header or an MP4 box, which the standard sniffer doesn't know.
func looksLikeAudio(b []byte) string {
	if len(b) > 2 && b[0] == 0xFF && b[1]&0xE0 == 0xE0 {
		return "audio/mpeg"
	}
	if len(b) > 12 && string(b[4:8]) == "ftyp" {
		return "audio/mp4"
	}
	return ""
}

var mediaIDRe = func(id string) bool {
	if len(id) != 26 || !strings.HasPrefix(id, "m_") {
		return false
	}
	_, err := hex.DecodeString(id[2:])
	return err == nil
}

func (s *Store) mediaInfo(id string) (Media, error) {
	if !mediaIDRe(id) {
		return Media{}, errors.New("bad media id")
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, "media", id+".json"))
	if err != nil {
		return Media{}, err
	}
	var m Media
	if err := json.Unmarshal(raw, &m); err != nil {
		return Media{}, err
	}
	return m, nil
}

// MediaPath returns where a stored file is, and its type.
func (s *Store) MediaPath(id string) (string, Media, error) {
	m, err := s.mediaInfo(id)
	if err != nil {
		return "", Media{}, err
	}
	return filepath.Join(s.dir, "media", id), m, nil
}

// Retention: resolved cards go after this long, and media nothing uses after a day.
const keepResolved = 120 * 24 * time.Hour

// Prune drops old resolved cards and unused media. It runs at start and from the relay every few hours.
func (s *Store) Prune() { s.prune() }

func (s *Store) prune() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	used := map[string]bool{}
	for id, n := range s.cards {
		if n.ResolvedAt != nil && now.Sub(*n.ResolvedAt) > keepResolved {
			s.removeCardLocked(id)
			continue
		}
		for _, im := range n.Images {
			used[im.Media] = true
		}
	}
	for _, snd := range s.meta.Sounds {
		used[snd.Media] = true
	}
	entries, err := os.ReadDir(filepath.Join(s.dir, "media"))
	if err != nil {
		return
	}
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".json")
		if !mediaIDRe(id) || used[id] {
			continue
		}
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > 24*time.Hour {
			_ = os.Remove(filepath.Join(s.dir, "media", e.Name()))
		}
	}
}

// HandoffBoard is the dashboard handoffs between agents appear on. It is made when first needed.
const HandoffBoard = "agent-handoffs"

func (s *Store) findInboxLocked(ref string) *Inbox {
	ref = strings.TrimSpace(ref)
	for i := range s.meta.Inboxes {
		if s.meta.Inboxes[i].ID == strings.ToLower(ref) || strings.EqualFold(s.meta.Inboxes[i].Name, oneLine(ref)) {
			return &s.meta.Inboxes[i]
		}
	}
	return nil
}

// InboxSpec is what can be set on an inbox. Nil fields are left as they are.
type InboxSpec struct {
	Name        string  `json:"name"`
	NewName     *string `json:"new_name"`
	Description *string `json:"description"`
	WakeSession *string `json:"wake_session"`
	WakeTask    *string `json:"wake_task"`
	WakeNote    *string `json:"wake_note"`
}

var wakeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{0,80}$`)

// SaveInbox creates an inbox, or changes the one with that name.
func (s *Store) SaveInbox(c Caller, spec InboxSpec) (Inbox, bool, error) {
	name := oneLine(spec.Name)
	if name == "" || len([]rune(name)) > 60 {
		return Inbox{}, false, errors.New("an inbox name needs 1 to 60 characters")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.findInboxLocked(name)
	created := in == nil
	now := s.now()
	var next Inbox
	if created {
		if len(s.meta.Inboxes) >= maxInboxes {
			return Inbox{}, false, errors.New("too many inboxes")
		}
		next = Inbox{Name: name, CreatedBy: c.Email, CreatedAt: now}
		next.ID = slug(name)
		if next.ID == "" {
			next.ID = "inbox"
		}
		base := next.ID
		for i := 2; s.findInboxLocked(next.ID) != nil; i++ {
			next.ID = fmt.Sprintf("%s-%d", base, i)
		}
	} else {
		next = *in
	}
	if spec.NewName != nil {
		nn := oneLine(*spec.NewName)
		if nn == "" || len([]rune(nn)) > 60 {
			return Inbox{}, false, errors.New("an inbox name needs 1 to 60 characters")
		}
		if other := s.findInboxLocked(nn); other != nil && other.ID != next.ID {
			return Inbox{}, false, fmt.Errorf("there is already an inbox called %s", other.Name)
		}
		next.Name = nn
	}
	if spec.Description != nil {
		next.Description = oneLine(*spec.Description)
		if err := checkLen("description", next.Description, maxDescription); err != nil {
			return Inbox{}, false, err
		}
	}
	for _, w := range []struct {
		in  *string
		out *string
	}{{spec.WakeSession, &next.WakeSession}, {spec.WakeTask, &next.WakeTask}} {
		if w.in != nil {
			if !wakeRe.MatchString(*w.in) {
				return Inbox{}, false, errors.New("wake_session and wake_task must be IDs like session_01ab or trig_01ab")
			}
			*w.out = *w.in
		}
	}
	if spec.WakeNote != nil {
		next.WakeNote = oneLine(*spec.WakeNote)
		if err := checkLen("wake_note", next.WakeNote, 500); err != nil {
			return Inbox{}, false, err
		}
	}
	next.UpdatedAt = now
	before := append([]Inbox{}, s.meta.Inboxes...)
	if created {
		s.meta.Inboxes = append(s.meta.Inboxes, next)
	} else {
		*in = next
	}
	if err := s.saveMetaLocked(); err != nil {
		s.meta.Inboxes = before
		return Inbox{}, false, err
	}
	s.emitBoardsLocked()
	return next, created, nil
}

// DeleteInbox removes an inbox. Its handoffs stay on the handoff board, no longer tied to an inbox.
func (s *Store) DeleteInbox(ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.findInboxLocked(ref)
	if in == nil {
		return fmt.Errorf("there is no inbox %q", ref)
	}
	id := in.ID
	before := append([]Inbox{}, s.meta.Inboxes...)
	kept := s.meta.Inboxes[:0:0]
	for _, x := range s.meta.Inboxes {
		if x.ID != id {
			kept = append(kept, x)
		}
	}
	s.meta.Inboxes = kept
	if err := s.saveMetaLocked(); err != nil {
		s.meta.Inboxes = before
		return err
	}
	s.emitBoardsLocked()
	return nil
}

// Inbox returns one inbox.
func (s *Store) Inbox(ref string) (Inbox, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.findInboxLocked(ref)
	if in == nil {
		return Inbox{}, false
	}
	return *in, true
}

// EnsureHandoffBoard makes the handoff board if it isn't there.
func (s *Store) EnsureHandoffBoard(c Caller) error {
	s.mu.Lock()
	exists := s.findBoardLocked(HandoffBoard) != nil
	s.mu.Unlock()
	if exists {
		return nil
	}
	name, color, icon, style := "Agent handoffs", "#5b5bd6", "🤝", "quiet"
	_, err := s.CreateDashboard(c, BoardSpec{Name: &name, Color: &color, Icon: &icon, Style: &style})
	if err != nil && s.findBoardID(HandoffBoard) {
		return nil
	}
	return err
}

func (s *Store) findBoardID(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.findBoardLocked(id) != nil
}

// Handoff posts a message from one agent to another project's inbox. It shows on the handoff board.
func (s *Store) Handoff(c Caller, n Notification) (Notification, bool, Inbox, error) {
	in, ok := s.Inbox(n.Inbox)
	if !ok {
		return Notification{}, false, Inbox{}, fmt.Errorf("there is no inbox %q; list_inboxes shows them", n.Inbox)
	}
	if err := s.EnsureHandoffBoard(c); err != nil {
		return Notification{}, false, Inbox{}, err
	}
	n.Inbox = in.ID
	if n.Icon == "" {
		n.Icon = "🤝"
	}
	out, created, err := s.Notify(c, HandoffBoard, n, false)
	return out, created, in, err
}

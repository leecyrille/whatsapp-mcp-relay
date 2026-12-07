package dash

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Account is what one agent login may do. The user sets these in the app; agents can't change them.
type Account struct {
	Email string `json:"email"`
	// Name is how its cards are shown, such as "Claude (work)". Empty uses what the MCP server sends.
	Name string `json:"name,omitempty"`
	// Admin sees and manages everything, as the user does in the app.
	Admin bool `json:"admin,omitempty"`
	// SeeAll reads every agent's cards and replies. SeeAgents reads only these logins' cards, besides its own.
	SeeAll    bool     `json:"see_all,omitempty"`
	SeeAgents []string `json:"see_agents,omitempty"`
	// Boards limits it to these dashboards (ids), for posting and reading. Empty means every dashboard.
	Boards []string `json:"boards,omitempty"`
	// Inboxes limits which handoff inboxes it can read. Empty means every inbox. Anyone may send to any inbox.
	Inboxes []string `json:"inboxes,omitempty"`
	// ManageBoards lets it create, change and delete dashboards, inboxes, sounds and styles.
	ManageBoards bool `json:"manage_boards,omitempty"`
	// Blocked turns the login away from the dashboards completely.
	Blocked   bool      `json:"blocked,omitempty"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// DefaultAccount is what a login gets the first time it calls: its own cards only, every board, and it may
// create and change dashboards (agents are expected to on request), but not read other agents' work.
func DefaultAccount(email string, now time.Time) Account {
	return Account{Email: email, ManageBoards: true, FirstSeen: now, LastSeen: now}
}

// Perm is an account's effective rights for one request.
type Perm struct {
	Account Account
	all     bool
	see     map[string]bool
	boards  map[string]bool
	inboxes map[string]bool
}

func set(list []string) map[string]bool {
	if len(list) == 0 {
		return nil
	}
	m := map[string]bool{}
	for _, x := range list {
		m[strings.ToLower(strings.TrimSpace(x))] = true
	}
	return m
}

// SeesAll is true for the user and for admin or see-all logins.
func (p Perm) SeesAll() bool { return p.all || p.Account.SeeAll }

// Admin is true for the user and admin logins.
func (p Perm) Admin() bool { return p.all }

// CanManage covers creating, changing and deleting dashboards, inboxes, sounds and styles.
func (p Perm) CanManage() bool { return p.all || p.Account.ManageBoards }

// CanUseBoard says whether it may post to or read a dashboard.
func (p Perm) CanUseBoard(id string) bool {
	return p.all || p.boards == nil || p.boards[id] || id == HandoffBoard
}

// CanReadInbox says whether it may read an inbox's handoffs.
func (p Perm) CanReadInbox(id string) bool { return p.all || p.inboxes == nil || p.inboxes[id] }

// CanSee says whether a card is visible to this login.
func (p Perm) CanSee(n *Notification) bool {
	if p.all {
		return true
	}
	if n.Inbox != "" && p.CanReadInbox(n.Inbox) {
		return true
	}
	if !p.CanUseBoard(n.Dashboard) {
		return false
	}
	mine := strings.EqualFold(n.Agent, p.Account.Email)
	return mine || p.Account.SeeAll || p.see[strings.ToLower(n.Agent)]
}

// CanChange covers editing and deleting a card: its own, or any for an admin.
func (p Perm) CanChange(n *Notification) bool {
	return p.all || strings.EqualFold(n.Agent, p.Account.Email)
}

func (s *Store) findAccountLocked(email string) *Account {
	for i := range s.meta.Accounts {
		if strings.EqualFold(s.meta.Accounts[i].Email, email) {
			return &s.meta.Accounts[i]
		}
	}
	return nil
}

// SeedAdmins makes these logins admins if they aren't listed yet. It never demotes anyone, so the app's
// settings win after the first start.
func (s *Store) SeedAdmins(emails []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	now := s.now()
	for _, e := range emails {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" || s.findAccountLocked(e) != nil {
			continue
		}
		a := DefaultAccount(e, now)
		a.Admin, a.SeeAll = true, true
		s.meta.Accounts = append(s.meta.Accounts, a)
		changed = true
	}
	if changed {
		return s.saveMetaLocked()
	}
	return nil
}

// Perms works out what a caller may do, registering an agent login the first time it calls so it shows in the
// app's settings. The user in the app may do everything.
func (s *Store) Perms(c Caller) (Perm, error) {
	if !c.Agent {
		return Perm{all: true, Account: Account{Email: c.Email, Admin: true, SeeAll: true, ManageBoards: true}}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	a := s.findAccountLocked(c.Email)
	if a == nil {
		s.meta.Accounts = append(s.meta.Accounts, DefaultAccount(strings.ToLower(c.Email), now))
		a = &s.meta.Accounts[len(s.meta.Accounts)-1]
		_ = s.saveMetaLocked()
		s.emitBoardsLocked()
	} else if now.Sub(a.LastSeen) > time.Hour {
		// Recorded at most hourly, so a busy agent doesn't rewrite the file on every call.
		a.LastSeen = now
		_ = s.saveMetaLocked()
	}
	if a.Blocked {
		return Perm{}, errors.New("this login has been turned away from the dashboards in the app's settings")
	}
	return Perm{Account: *a, all: a.Admin, see: set(a.SeeAgents), boards: set(a.Boards), inboxes: set(a.Inboxes)}, nil
}

// Accounts lists every agent login, most recently seen first.
func (s *Store) Accounts() []Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Account{}, s.meta.Accounts...)
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	return out
}

// SaveAccount sets a login's rights. Only the user, from the app, can call this.
func (s *Store) SaveAccount(a Account) (Account, error) {
	a.Email = strings.ToLower(strings.TrimSpace(a.Email))
	if !strings.Contains(a.Email, "@") || len(a.Email) > 200 {
		return Account{}, errors.New("an account needs an email address")
	}
	a.Name = oneLine(a.Name)
	if err := checkLen("name", a.Name, 60); err != nil {
		return Account{}, err
	}
	for _, list := range [][]string{a.SeeAgents, a.Boards, a.Inboxes} {
		if len(list) > 100 {
			return Account{}, errors.New("too many entries")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range a.Boards {
		if s.findBoardLocked(b) == nil {
			return Account{}, fmt.Errorf("there is no dashboard %q", b)
		}
	}
	for _, in := range a.Inboxes {
		if s.findInboxLocked(in) == nil {
			return Account{}, fmt.Errorf("there is no inbox %q", in)
		}
	}
	now := s.now()
	if old := s.findAccountLocked(a.Email); old != nil {
		a.FirstSeen, a.LastSeen = old.FirstSeen, old.LastSeen
		*old = a
	} else {
		a.FirstSeen, a.LastSeen = now, time.Time{}
		s.meta.Accounts = append(s.meta.Accounts, a)
	}
	if err := s.saveMetaLocked(); err != nil {
		return Account{}, err
	}
	s.emitBoardsLocked()
	return a, nil
}

// DeleteAccount forgets a login's settings. If it calls again it starts from the defaults.
func (s *Store) DeleteAccount(email string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.meta.Accounts {
		if strings.EqualFold(s.meta.Accounts[i].Email, email) {
			s.meta.Accounts = append(s.meta.Accounts[:i], s.meta.Accounts[i+1:]...)
			if err := s.saveMetaLocked(); err != nil {
				return err
			}
			s.emitBoardsLocked()
			return nil
		}
	}
	return fmt.Errorf("there is no account %s", email)
}

// NameFor is how a caller's cards are shown: the name set in the app, if any.
func (s *Store) NameFor(c Caller) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.findAccountLocked(c.Email); a != nil && a.Name != "" {
		return a.Name
	}
	return c.Name
}

func (s *Store) boardID(ref string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.findBoardLocked(ref); d != nil {
		return d.ID, true
	}
	return "", false
}

// byKey finds the card on a board that an agent's key would update.
func (s *Store) byKey(board, key string) (Notification, bool) {
	key = oneLine(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.findBoardLocked(board)
	if d == nil || key == "" {
		return Notification{}, false
	}
	for _, n := range s.cards {
		if n.Dashboard == d.ID && n.Key == key {
			return *n, true
		}
	}
	return Notification{}, false
}

// mediaVisible says whether a login may download a stored file: a sound, or a picture on a card it can see.
func (s *Store) mediaVisible(p Perm, id string) bool {
	if p.SeesAll() {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, snd := range s.meta.Sounds {
		if snd.Media == id {
			return true
		}
	}
	for _, n := range s.cards {
		for _, im := range n.Images {
			if im.Media == id && p.CanSee(n) {
				return true
			}
		}
	}
	return false
}

func (s *Store) styleExists(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.meta.Styles {
		if strings.EqualFold(x.Name, oneLine(name)) {
			return true
		}
	}
	return false
}

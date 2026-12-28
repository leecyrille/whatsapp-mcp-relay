package dash

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Shipment is one parcel, or one paid order that hasn't shipped, as the shop last reported it.
type Shipment struct {
	ID         string     `json:"id"`
	Order      string     `json:"order"` // Such as #1042.
	OrderLink  string     `json:"order_link,omitempty"`
	Name       string     `json:"name,omitempty"`
	Place      string     `json:"place,omitempty"`
	Country    string     `json:"country,omitempty"` // Two letters. Empty when the shop won't say.
	Service    string     `json:"service,omitempty"` // What the customer chose at checkout.
	Unshipped  bool       `json:"unshipped,omitempty"`
	Carrier    string     `json:"carrier,omitempty"`
	Number     string     `json:"number,omitempty"`
	Link       string     `json:"link,omitempty"`
	Raw        string     `json:"raw,omitempty"` // The shop's own status, such as IN_TRANSIT.
	Start      time.Time  `json:"start"`         // When the label was made, or an unshipped order placed.
	InTransit  *time.Time `json:"in_transit,omitempty"`
	Delivered  *time.Time `json:"delivered,omitempty"`
	Estimate   *time.Time `json:"estimate,omitempty"`
	LastScan   string     `json:"last_scan,omitempty"`
	LastScanAt *time.Time `json:"last_scan_at,omitempty"`
}

// ShipmentView is a shipment with today's verdict on it.
type ShipmentView struct {
	Shipment
	State    string     `json:"state"` // look, unshipped, moving, delivered or sorted
	Why      string     `json:"why"`
	Day      int        `json:"day"`
	Limit    int        `json:"limit"`
	SortedAt *time.Time `json:"sorted_at,omitempty"`
	problem  string     // What is wrong, for alerting once per problem.
}

// ShipLimits are how many days pass before a parcel needs a look.
type ShipLimits struct {
	Canada    int `json:"canada"`
	US        int `json:"us"`
	Air       int `json:"air"`
	Surface   int `json:"surface"`
	Courier   int `json:"courier"`
	Unshipped int `json:"unshipped"`
	NoScan    int `json:"no_scan"`
	Quiet     int `json:"quiet"`
}

// DefaultShipLimits are used until the user changes them in the app.
var DefaultShipLimits = ShipLimits{Canada: 10, US: 21, Air: 30, Surface: 60, Courier: 10, Unshipped: 3, NoScan: 5, Quiet: 10}

func (l ShipLimits) check() error {
	for _, v := range []int{l.Canada, l.US, l.Air, l.Surface, l.Courier, l.Unshipped, l.NoScan, l.Quiet} {
		if v < 1 || v > 180 {
			return errors.New("each limit must be 1 to 180 days")
		}
	}
	return nil
}

type shipData struct {
	Shipments []Shipment           `json:"shipments"`
	SyncedAt  time.Time            `json:"synced_at"`
	Limits    ShipLimits           `json:"limits"`
	Sorted    map[string]time.Time `json:"sorted"`
	Alerted   map[string]string    `json:"alerted"` // Shipment ID to the problem last alerted.
	Started   bool                 `json:"started"` // The first look has been posted.
}

// ShipFetch reads every recent shipment from the shop.
type ShipFetch func(ctx context.Context) ([]Shipment, error)

// Shipments tracks parcels and posts a card when one needs a look. It works without any agent running.
type Shipments struct {
	store *Store
	board string
	fetch ShipFetch
	path  string
	now   func() time.Time

	syncing sync.Mutex // One sync at a time.
	mu      sync.Mutex
	data    shipData
	lastErr string
}

var shipCaller = Caller{Email: "shipments@relay", Name: "Shipments", Agent: true}

const (
	shipStale    = 24 * time.Hour
	shipStaleKey = "shipments-stale"
)

// EnableShipments turns shipment tracking on, with its cards going to board.
func (s *Store) EnableShipments(board string, fetch ShipFetch) (*Shipments, error) {
	sh := &Shipments{store: s, board: board, fetch: fetch, path: filepath.Join(s.dir, "shipments.json"), now: s.now}
	sh.data.Limits = DefaultShipLimits
	raw, err := os.ReadFile(sh.path)
	if err == nil {
		err = json.Unmarshal(raw, &sh.data)
		if err != nil {
			return nil, fmt.Errorf("shipments.json is damaged: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if sh.data.Limits.check() != nil {
		sh.data.Limits = DefaultShipLimits
	}
	if sh.data.Sorted == nil {
		sh.data.Sorted = map[string]time.Time{}
	}
	if sh.data.Alerted == nil {
		sh.data.Alerted = map[string]string{}
	}
	s.mu.Lock()
	s.ships = sh
	s.mu.Unlock()
	return sh, nil
}

func (s *Store) shipments() *Shipments {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ships
}

// Run syncs now and then every so often, until ctx ends.
func (sh *Shipments) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		_ = sh.Sync(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Sync reads the shop, then posts and closes cards to match. A failed read keeps the last good list.
func (sh *Shipments) Sync(ctx context.Context) error {
	sh.syncing.Lock()
	defer sh.syncing.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	list, err := sh.fetch(ctx)
	sh.mu.Lock()
	if err != nil {
		sh.lastErr = err.Error()
	} else {
		sh.lastErr = ""
		sh.data.Shipments, sh.data.SyncedAt = list, sh.now()
		have := map[string]bool{}
		for _, x := range list {
			have[x.ID] = true
		}
		for id := range sh.data.Sorted {
			if !have[id] {
				delete(sh.data.Sorted, id)
			}
		}
		if e := sh.saveLocked(); e != nil {
			err = e
			sh.lastErr = e.Error()
		}
	}
	sh.mu.Unlock()
	sh.cards()
	sh.store.emit(map[string]any{"type": "dash", "op": "shipments"})
	return err
}

func (sh *Shipments) saveLocked() error { return writeAtomic(sh.path, sh.data) }

func days(from, to time.Time) int {
	if d := int(to.Sub(from).Hours() / 24); d > 0 {
		return d
	}
	return 0
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

var (
	courierRe = regexp.MustCompile(`(?i)\b(ups|dhl|fedex|purolator)\b`)
	surfaceRe = regexp.MustCompile(`(?i)surface`)
)

// judge says what state a shipment is in today.
func judge(x Shipment, l ShipLimits, now time.Time) ShipmentView {
	v := ShipmentView{Shipment: x, Day: days(x.Start, now)}
	look := func(problem, why string) ShipmentView {
		v.State, v.problem, v.Why = "look", problem, why
		return v
	}
	if x.Unshipped {
		v.Limit, v.State = l.Unshipped, "unshipped"
		v.Why = "Paid today, not shipped"
		if v.Day > 0 {
			v.Why = "Paid " + count(v.Day, "day") + " ago, not shipped"
		}
		if v.Day >= v.Limit {
			return look("unshipped", v.Why)
		}
		return v
	}
	courier := courierRe.MatchString(x.Carrier)
	surface := !courier && surfaceRe.MatchString(x.Service)
	switch {
	case courier:
		v.Limit = l.Courier
	case surface:
		v.Limit = l.Surface
	case x.Country == "CA":
		v.Limit = l.Canada
	case x.Country == "US":
		v.Limit = l.US
	default:
		v.Limit = l.Air
	}
	if x.Delivered != nil || x.Raw == "DELIVERED" {
		v.State, v.Why = "delivered", "Delivered"
		return v
	}
	switch x.Raw {
	case "NOT_DELIVERED", "FAILURE":
		return look("failed", "Carrier says not delivered")
	case "ATTEMPTED_DELIVERY":
		return look("attempted", "Delivery was attempted")
	case "READY_FOR_PICKUP":
		return look("pickup", "Waiting for the customer to pick up")
	}
	if v.Day >= v.Limit {
		if x.Number == "" {
			return look("late", "No tracking, sent "+count(v.Day, "day")+" ago")
		}
		return look("late", "Late, "+count(v.Day, "day")+" since the label")
	}
	if x.Estimate != nil && now.Sub(*x.Estimate) > 48*time.Hour {
		return look("overdue", "Past its estimated date")
	}
	if x.Number != "" && x.InTransit == nil && v.Day >= l.NoScan {
		return look("no_scan", "No carrier scan after "+count(v.Day, "day"))
	}
	if x.Number != "" && x.InTransit != nil && !surface {
		last := *x.InTransit
		if x.LastScanAt != nil && x.LastScanAt.After(last) {
			last = *x.LastScanAt
		}
		if q := days(last, now); q >= l.Quiet {
			return look("quiet", "No new scan for "+count(q, "day"))
		}
	}
	v.State = "moving"
	switch {
	case x.Number == "":
		v.Why = "No tracking, sent " + count(v.Day, "day") + " ago"
	case x.InTransit == nil:
		v.Why = "Label made, waiting for the first scan"
	default:
		v.Why = "On the way"
	}
	return v
}

func (sh *Shipments) viewsLocked() []ShipmentView {
	now := sh.now()
	out := make([]ShipmentView, 0, len(sh.data.Shipments))
	for _, x := range sh.data.Shipments {
		v := judge(x, sh.data.Limits, now)
		if at, ok := sh.data.Sorted[x.ID]; ok && v.State != "delivered" {
			v.State, v.SortedAt, v.problem = "sorted", &at, ""
		}
		out = append(out, v)
	}
	rank := map[string]int{"look": 0, "unshipped": 1, "moving": 2, "sorted": 3, "delivered": 4}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.State != b.State {
			return rank[a.State] < rank[b.State]
		}
		if a.State == "delivered" || a.State == "sorted" {
			return a.Start.After(b.Start)
		}
		return a.Day*b.Limit > b.Day*a.Limit
	})
	return out
}

// ShipmentsDoc is the whole Shipments tab.
type ShipmentsDoc struct {
	Enabled   bool           `json:"enabled"`
	SyncedAt  *time.Time     `json:"synced_at,omitempty"`
	Error     string         `json:"error,omitempty"`
	Limits    ShipLimits     `json:"limits"`
	Shipments []ShipmentView `json:"shipments"`
}

// Doc returns what the tab shows.
func (sh *Shipments) Doc() ShipmentsDoc {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	d := ShipmentsDoc{Enabled: true, Error: sh.lastErr, Limits: sh.data.Limits, Shipments: sh.viewsLocked()}
	if !sh.data.SyncedAt.IsZero() {
		t := sh.data.SyncedAt
		d.SyncedAt = &t
	}
	return d
}

// SetSorted marks a shipment as dealt with, or takes the mark away.
func (sh *Shipments) SetSorted(id string, on bool) error {
	sh.mu.Lock()
	found := false
	for _, x := range sh.data.Shipments {
		found = found || x.ID == id
	}
	if !found {
		sh.mu.Unlock()
		return errors.New("there is no such shipment")
	}
	before, had := sh.data.Sorted[id]
	if on {
		sh.data.Sorted[id] = sh.now()
	} else {
		delete(sh.data.Sorted, id)
	}
	err := sh.saveLocked()
	if err != nil {
		if had {
			sh.data.Sorted[id] = before
		} else {
			delete(sh.data.Sorted, id)
		}
	}
	sh.mu.Unlock()
	if err == nil {
		sh.cards()
		sh.store.emit(map[string]any{"type": "dash", "op": "shipments"})
	}
	return err
}

// SetLimits changes when parcels count as late.
func (sh *Shipments) SetLimits(l ShipLimits) error {
	if err := l.check(); err != nil {
		return err
	}
	sh.mu.Lock()
	old := sh.data.Limits
	sh.data.Limits = l
	err := sh.saveLocked()
	if err != nil {
		sh.data.Limits = old
	}
	sh.mu.Unlock()
	if err == nil {
		sh.cards()
		sh.store.emit(map[string]any{"type": "dash", "op": "shipments"})
	}
	return err
}

func shipCard(v ShipmentView) Notification {
	n := Notification{
		Key: "shipment-" + v.ID, Title: v.Order + ": " + v.Why, Subtitle: strings.Trim(v.Name+", "+v.Place, ", "),
		Priority: "high", Style: "shipping", Sound: "parcel", Link: v.OrderLink, LinkLabel: "Open the order",
		Fields:  []Field{{Label: "Service", Value: v.Service}, {Label: "Day", Value: fmt.Sprintf("%d (limit %d)", v.Day, v.Limit)}},
		Summary: "Open the Shipments tab to see it with the others, or to mark it sorted.",
	}
	if v.Number != "" {
		n.Fields = append(n.Fields, Field{Label: "Tracking", Value: strings.TrimSpace(v.Carrier + " " + v.Number), Link: v.Link})
	}
	if v.LastScan != "" && v.LastScanAt != nil {
		n.Fields = append(n.Fields, Field{Label: "Last scan", Value: v.LastScan + ", " + v.LastScanAt.Local().Format("Jan 2")})
	}
	kept := n.Fields[:0]
	for _, f := range n.Fields {
		if f.Value != "" {
			kept = append(kept, f)
		}
	}
	n.Fields = kept
	return n
}

func (sh *Shipments) closeCard(key string) {
	if n, ok := sh.store.byKey(sh.board, key); ok && (n.Status == "open" || n.Status == "snoozed") {
		_, _ = sh.store.SetStatus(shipCaller, n.ID, "done", nil, "")
	}
}

func (sh *Shipments) post(n Notification) bool {
	// A card the user already closed comes back when something new is wrong. A snoozed one stays snoozed.
	if old, ok := sh.store.byKey(sh.board, n.Key); ok && (old.Status == "done" || old.Status == "dismissed") {
		_, _ = sh.store.SetStatus(shipCaller, old.ID, "open", nil, "")
	}
	_, _, err := sh.store.Notify(shipCaller, sh.board, n, true)
	return err == nil
}

// cards posts one card per new problem and closes those that are over. New ones wait for daytime, since a
// parcel crosses its limit at any hour. The first look is one card, so old parcels don't arrive as a flood.
func (sh *Shipments) cards() {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	now := sh.now()
	hour := now.Local().Hour()
	awake := hour >= 8 && hour < 20
	if sh.data.SyncedAt.IsZero() {
		return
	}
	if now.Sub(sh.data.SyncedAt) > shipStale {
		// Old data can't be trusted to say what's late, so say that instead.
		if awake && sh.data.Alerted[shipStaleKey] == "" && sh.post(Notification{Key: shipStaleKey, Title: "Shipment tracking has stopped updating",
			Priority: "high", Style: "warning", Summary: "Shopify hasn't answered since " + sh.data.SyncedAt.Local().Format("Jan 2, 3:04 PM") + ". Late parcels won't be noticed until it does.\n\n" + sh.lastErr}) {
			sh.data.Alerted[shipStaleKey] = "stale"
			_ = sh.saveLocked()
		}
		return
	}
	changed := false
	if sh.data.Alerted[shipStaleKey] != "" {
		sh.closeCard(shipStaleKey)
		delete(sh.data.Alerted, shipStaleKey)
		changed = true
	}
	open := map[string]bool{}
	var fresh []ShipmentView
	for _, v := range sh.viewsLocked() {
		if v.State != "look" {
			continue
		}
		open[v.ID] = true
		if sh.data.Alerted[v.ID] != v.problem {
			fresh = append(fresh, v)
		}
	}
	for id := range sh.data.Alerted {
		if !open[id] {
			sh.closeCard("shipment-" + id)
			delete(sh.data.Alerted, id)
			changed = true
		}
	}
	if awake && !sh.data.Started {
		ok := true
		if len(fresh) > 0 {
			lines := []string{}
			for _, v := range fresh {
				lines = append(lines, "- "+v.Order+" "+v.Name+": "+v.Why)
			}
			verb := " need a look"
			if len(fresh) == 1 {
				verb = " needs a look"
			}
			ok = sh.post(Notification{Key: "shipments-first-look", Title: count(len(fresh), "parcel") + verb, Priority: "high", Style: "shipping", Sound: "parcel",
				Summary: strings.Join(lines, "\n") + "\n\nThe Shipments tab has the details. From now on each new problem gets its own card."})
		}
		if ok {
			for _, v := range fresh {
				sh.data.Alerted[v.ID] = v.problem
			}
			sh.data.Started, changed = true, true
		}
	} else if awake {
		for _, v := range fresh {
			if sh.post(shipCard(v)) {
				sh.data.Alerted[v.ID] = v.problem
				changed = true
			}
		}
	}
	if changed {
		_ = sh.saveLocked()
	}
}

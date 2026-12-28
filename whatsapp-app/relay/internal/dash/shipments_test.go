package dash

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type shipRig struct {
	*Shipments
	s    *Store
	list []Shipment
	err  error
	at   time.Time
}

func ships(t *testing.T) *shipRig {
	t.Helper()
	s, _, _ := open(t)
	r := &shipRig{s: s, at: time.Date(2026, 6, 15, 12, 0, 0, 0, time.Local)}
	s.now = func() time.Time { return r.at }
	sh, err := s.EnableShipments("general", func(context.Context) ([]Shipment, error) { return r.list, r.err })
	if err != nil {
		t.Fatal(err)
	}
	r.Shipments = sh
	return r
}

func (r *shipRig) ago(d int) *time.Time { t := r.at.AddDate(0, 0, -d); return &t }

func (r *shipRig) open() []string {
	list, _ := r.s.List(Filter{Status: "open", Limit: 100})
	out := []string{}
	for _, n := range list {
		out = append(out, n.Title)
	}
	return out
}

func TestJudge(t *testing.T) {
	r := ships(t)
	p := func(country, carrier, number, service string, day int) Shipment {
		return Shipment{ID: "x", Country: country, Carrier: carrier, Number: number, Service: service, Start: *r.ago(day)}
	}
	moving := func(x Shipment, scan int) Shipment {
		x.InTransit, x.LastScanAt = r.ago(x.dayOf(r.at)), r.ago(scan)
		return x
	}
	estimate := moving(p("NL", "UPS®", "1Z", "Express", 6), 1)
	estimate.Estimate = r.ago(3)
	failed := p("US", "Canada Post", "1", "", 1)
	failed.Raw = "NOT_DELIVERED"
	delivered := p("US", "Canada Post", "1", "", 90)
	delivered.Raw = "DELIVERED"
	order := Shipment{ID: "o", Unshipped: true, Start: *r.ago(3)}
	for _, c := range []struct {
		name    string
		x       Shipment
		state   string
		problem string
	}{
		{"untracked and new", p("AU", "", "", "Small Packet International Air", 29), "moving", ""},
		{"untracked too long", p("AU", "", "", "Small Packet International Air", 30), "look", "late"},
		{"US moving", moving(p("US", "Canada Post", "1", "Small Packet USA Air", 20), 2), "moving", ""},
		{"US late", moving(p("US", "Canada Post", "1", "Small Packet USA Air", 21), 1), "look", "late"},
		{"Canada late", moving(p("CA", "Canada Post", "1", "Expedited Parcel", 10), 1), "look", "late"},
		{"surface gets longer, and may go quiet", moving(p("GB", "Canada Post One Balance™", "1", "Small Packet International Surface", 59), 40), "moving", ""},
		{"never scanned", p("US", "Canada Post", "1", "Tracked Packet USA", 5), "look", "no_scan"},
		{"gone quiet", moving(p("US", "Canada Post", "1", "Tracked Packet USA", 15), 10), "look", "quiet"},
		{"past its estimate", estimate, "look", "overdue"},
		{"not delivered", failed, "look", "failed"},
		{"delivered long ago", delivered, "delivered", ""},
		{"courier upgrade of surface mail", moving(p("FR", "UPS", "1", "Small Packet International Surface", 10), 1), "look", "late"},
		{"not shipped", order, "look", "unshipped"},
	} {
		if v := judge(c.x, DefaultShipLimits, r.at); v.State != c.state || v.problem != c.problem {
			t.Errorf("%s: got %s/%s (%s)", c.name, v.State, v.problem, v.Why)
		}
	}
}

func (x Shipment) dayOf(now time.Time) int { return days(x.Start, now) }

func TestCardsComeOncePerProblemAndCloseThemselves(t *testing.T) {
	r := ships(t)
	r.list = []Shipment{{ID: "f1", Order: "#1", Start: *r.ago(40)}, {ID: "f2", Order: "#2", Start: *r.ago(40)}, {ID: "f3", Order: "#3", Number: "9", Start: *r.ago(1)}}
	ctx := context.Background()
	if err := r.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if got := r.open(); len(got) != 1 || got[0] != "2 parcels need a look" {
		t.Fatalf("first look: %v", got)
	}
	_ = r.Sync(ctx)
	if got := r.open(); len(got) != 1 {
		t.Fatalf("a repeat posted again: %v", got)
	}
	// Overnight a parcel goes unscanned too long: the card waits for morning.
	r.at = time.Date(2026, 6, 20, 2, 0, 0, 0, time.Local)
	_ = r.Sync(ctx)
	if got := r.open(); len(got) != 1 {
		t.Fatalf("posted at night: %v", got)
	}
	r.at = time.Date(2026, 6, 20, 9, 0, 0, 0, time.Local)
	_ = r.Sync(ctx)
	if got := r.open(); len(got) != 2 || !strings.HasPrefix(got[0], "#3: No carrier scan") {
		t.Fatalf("morning: %v", got)
	}
	// Closed by the user, it stays closed for the same problem and comes back for a new one.
	n, _ := r.s.byKey("general", "shipment-f3")
	if _, err := r.s.SetStatus(user, n.ID, "done", nil, ""); err != nil {
		t.Fatal(err)
	}
	_ = r.Sync(ctx)
	if n, _ = r.s.byKey("general", "shipment-f3"); n.Status != "done" {
		t.Fatal("the same problem reopened it")
	}
	r.list[2].Raw = "NOT_DELIVERED"
	_ = r.Sync(ctx)
	if n, _ = r.s.byKey("general", "shipment-f3"); n.Status != "open" {
		t.Fatal("a new problem didn't reopen it")
	}
	r.list[2].Raw = "DELIVERED"
	_ = r.Sync(ctx)
	if n, _ = r.s.byKey("general", "shipment-f3"); n.Status != "done" {
		t.Fatal("delivery didn't close it")
	}
}

func TestSortedStaysQuietAndSurvivesARestart(t *testing.T) {
	r := ships(t)
	r.list = []Shipment{{ID: "f1", Order: "#1", Start: *r.ago(40)}}
	_ = r.Sync(context.Background())
	if err := r.SetSorted("nope", true); err == nil {
		t.Fatal("sorted a shipment that isn't there")
	}
	if err := r.SetSorted("f1", true); err != nil {
		t.Fatal(err)
	}
	again, err := r.s.EnableShipments("general", nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := again.Doc().Shipments; len(v) != 1 || v[0].State != "sorted" || v[0].SortedAt == nil {
		t.Fatalf("after a restart: %+v", v)
	}
	l := DefaultShipLimits
	l.US = 0
	if err := again.SetLimits(l); err == nil {
		t.Fatal("took a limit of 0")
	}
}

func TestAFailedReadKeepsTheListAndSaysWhenItGoesStale(t *testing.T) {
	r := ships(t)
	ctx := context.Background()
	r.list = []Shipment{{ID: "f1", Order: "#1", Number: "1", Start: *r.ago(1)}}
	_ = r.Sync(ctx)
	r.err = errors.New("can't reach Shopify")
	if err := r.Sync(ctx); err == nil {
		t.Fatal("no error")
	}
	if d := r.Doc(); len(d.Shipments) != 1 || d.Error == "" {
		t.Fatalf("%+v", d)
	}
	if got := r.open(); len(got) != 0 {
		t.Fatalf("one failure alerted: %v", got)
	}
	r.at = r.at.Add(25 * time.Hour)
	_ = r.Sync(ctx)
	_ = r.Sync(ctx)
	if got := r.open(); len(got) != 1 || !strings.Contains(got[0], "stopped updating") {
		t.Fatalf("stale: %v", got)
	}
	r.err = nil
	_ = r.Sync(ctx)
	if got := r.open(); len(got) != 0 {
		t.Fatalf("recovered: %v", got)
	}
}

func TestShipmentRoutes(t *testing.T) {
	r := ships(t)
	r.list = []Shipment{{ID: "f1", Order: "#1", Start: *r.ago(40)}}
	call := func(agentSide bool, method, path, body string) *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		who := user
		if agentSide {
			who = agent
		}
		Mount(mux, "/x", r.s, func(*http.Request) Caller { return who }, agentSide)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/x"+path, strings.NewReader(body)))
		return w
	}
	if w := call(false, "POST", "/shipments/refresh", "{}"); w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"look"`) {
		t.Fatalf("refresh: %d %s", w.Code, w.Body)
	}
	if w := call(false, "POST", "/shipments/f1/sorted", `{"sorted":true}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"sorted"`) {
		t.Fatalf("sorted: %d %s", w.Code, w.Body)
	}
	if w := call(true, "GET", "/shipments", ""); w.Code != 403 {
		t.Fatalf("a limited agent read every customer: %d", w.Code)
	}
	if w := call(true, "POST", "/shipments/f1/sorted", `{"sorted":false}`); w.Code == 200 {
		t.Fatal("an agent changed a shipment")
	}
}

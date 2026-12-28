package shopify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func client(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cred := filepath.Join(t.TempDir(), "cred.json")
	if err := os.WriteFile(cred, []byte("\xef\xbb\xbf"+`{"client_id":"id","client_secret":"made-up"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := New(Config{Shop: "example.myshopify.com", AdminHandle: "example", CredentialsFile: cred, Board: "general"})
	c.base = srv.URL
	return c
}

const first = `{"data":{"orders":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},"nodes":[
{"legacyResourceId":"11","name":"#11","createdAt":"2026-06-01T00:00:00Z","requiresShipping":true,"displayFulfillmentStatus":"FULFILLED","displayFinancialStatus":"PAID",
 "shippingAddress":{"name":"Sam Sample","city":"Leeds","provinceCode":null,"countryCodeV2":"GB"},"shippingLine":{"title":"Tracked Packet International"},
 "fulfillments":[{"id":"gid://shopify/Fulfillment/7","createdAt":"2026-06-02T00:00:00Z","status":"SUCCESS","displayStatus":"IN_TRANSIT","inTransitAt":"2026-06-03T00:00:00Z",
  "trackingInfo":[{"company":"Canada Post","number":"LX1","url":"javascript:alert(1)"}],"events":{"nodes":[{"status":"IN_TRANSIT","happenedAt":"2026-06-04T00:00:00Z","message":"Item processed"}]}},
  {"id":"gid://shopify/Fulfillment/8","createdAt":"2026-06-02T00:00:00Z","status":"CANCELLED","trackingInfo":[],"events":{"nodes":[]}}]},
{"legacyResourceId":"12","name":"#12","createdAt":"2026-06-01T00:00:00Z","requiresShipping":false,"displayFulfillmentStatus":"UNFULFILLED","displayFinancialStatus":"PAID","fulfillments":[]}]}}}`

// The shop hides addresses here, as Shopify does for some plans, and says so in errors.
const second = `{"errors":[{"message":"This app is not approved to access the name field"}],"data":{"orders":{"pageInfo":{"hasNextPage":false},"nodes":[
{"legacyResourceId":"13","name":"#13","createdAt":"2026-06-01T00:00:00Z","requiresShipping":true,"displayFulfillmentStatus":"UNFULFILLED","displayFinancialStatus":"PAID",
 "shippingAddress":null,"shippingLine":{"title":"Small Packet USA Air"},"fulfillments":[]}]}}}`

func TestFetchReadsEveryPageAndSignsInAgainOnce(t *testing.T) {
	logins, refused := 0, false
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/admin/oauth/access_token" {
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_secret") != "made-up" {
				w.WriteHeader(400)
				return
			}
			logins++
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":86399}`))
			return
		}
		if !refused {
			refused = true
			w.WriteHeader(401)
			return
		}
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if r.Header.Get("X-Shopify-Access-Token") != "tok" || strings.Contains(req.Query, "mutation") {
			w.WriteHeader(400)
			return
		}
		if req.Variables["after"] == "c1" {
			_, _ = w.Write([]byte(second))
		} else {
			_, _ = w.Write([]byte(first))
		}
	})
	list, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if logins != 2 || len(list) != 2 {
		t.Fatalf("logins %d, list %+v", logins, list)
	}
	a, b := list[0], list[1]
	if a.ID != "f7" || a.Place != "Leeds, GB" || a.Number != "LX1" || a.Link != "" || a.LastScan != "Item processed" || a.InTransit == nil {
		t.Errorf("parcel: %+v", a)
	}
	if b.ID != "o13" || !b.Unshipped || b.Country != "US" || b.Name != "" {
		t.Errorf("unshipped: %+v", b)
	}
}

func TestErrorsNeverHoldTheSecret(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) })
	_, err := c.Fetch(context.Background())
	if err == nil || strings.Contains(err.Error(), "made-up") {
		t.Fatalf("%v", err)
	}
	c.cfg.CredentialsFile += ".missing"
	if _, err := c.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "key isn't on the home PC") {
		t.Fatalf("%v", err)
	}
}

func TestValidate(t *testing.T) {
	good := Config{Shop: "example.myshopify.com", AdminHandle: "example", CredentialsFile: "x", Board: "general"}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.Shop = "evil.example.com"
	if bad.Validate() == nil {
		t.Fatal("took an address that isn't Shopify's")
	}
	if err := (*Config)(nil).Validate(); err != nil {
		t.Fatal(err)
	}
}

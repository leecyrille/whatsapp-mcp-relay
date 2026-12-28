// Package shopify reads recent orders and their parcels from one Shopify store, with an app made in the Dev
// Dashboard that may only read orders. It never writes to the store.
package shopify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"wa-relay/internal/dash"
)

// Config says which store to read.
type Config struct {
	// Shop is the store's own address, such as example.myshopify.com.
	Shop string `json:"shop"`
	// AdminHandle is the name in admin.shopify.com/store/<name>, for links to orders.
	AdminHandle string `json:"admin_handle"`
	// CredentialsFile holds {"client_id": "...", "client_secret": "..."}.
	CredentialsFile string `json:"credentials_file"`
	// Board is the dashboard that late parcels are posted to.
	Board string `json:"board"`
	// EveryMinutes is how often to look. 30 if left out.
	EveryMinutes int `json:"every_minutes,omitempty"`
}

var (
	shopRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.myshopify\.com$`)
	handleRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// Validate checks the settings without calling anyone.
func (c *Config) Validate() error {
	switch {
	case c == nil:
		return nil
	case !shopRe.MatchString(c.Shop):
		return errors.New("shopify.shop must look like example.myshopify.com")
	case !handleRe.MatchString(c.AdminHandle):
		return errors.New("shopify.admin_handle is required")
	case c.CredentialsFile == "":
		return errors.New("shopify.credentials_file is required")
	case c.Board == "":
		return errors.New("shopify.board is required")
	case c.EveryMinutes != 0 && (c.EveryMinutes < 5 || c.EveryMinutes > 1440):
		return errors.New("shopify.every_minutes must be 5 to 1440")
	}
	return nil
}

// Every is how long to wait between looks.
func (c *Config) Every() time.Duration {
	if c.EveryMinutes == 0 {
		return 30 * time.Minute
	}
	return time.Duration(c.EveryMinutes) * time.Minute
}

const (
	apiVersion = "2026-07"
	window     = 180 * 24 * time.Hour
	maxPages   = 20
	maxReply   = 16 << 20
)

// Client reads one store.
type Client struct {
	cfg  Config
	base string // Set by tests.
	http *http.Client
	now  func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

// New makes a client. The credentials are read when first needed, so a missing file shows in the app.
func New(cfg Config) *Client {
	return &Client{cfg: cfg, base: "https://" + cfg.Shop, http: &http.Client{Timeout: 45 * time.Second}, now: time.Now}
}

func (c *Client) do(req *http.Request, into any) (int, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, fmt.Errorf("can't reach Shopify: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("Shopify's answer was cut off: %w", err)
	}
	if resp.StatusCode != 200 {
		return resp.StatusCode, fmt.Errorf("Shopify answered %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return resp.StatusCode, errors.New("Shopify's answer wasn't readable")
	}
	return resp.StatusCode, nil
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && c.now().Before(c.expires) {
		return c.token, nil
	}
	raw, err := os.ReadFile(c.cfg.CredentialsFile)
	if err != nil {
		return "", errors.New("the Shopify app's key isn't on the home PC yet")
	}
	var cred struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
	}
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &cred); err != nil || cred.ID == "" || cred.Secret == "" {
		return "", errors.New("the Shopify app's key file isn't readable")
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {cred.ID}, "client_secret": {cred.Secret}}
	req, err := http.NewRequestWithContext(ctx, "POST", c.base+"/admin/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var out struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if _, err := c.do(req, &out); err != nil {
		return "", fmt.Errorf("signing in: %w", err)
	}
	if out.Token == "" {
		return "", errors.New("Shopify gave no access token")
	}
	c.token = out.Token
	c.expires = c.now().Add(time.Duration(out.Expires)*time.Second - 10*time.Minute)
	return c.token, nil
}

const ordersQuery = `query($after: String, $q: String) {
  orders(first: 50, after: $after, sortKey: CREATED_AT, reverse: true, query: $q) {
    pageInfo { hasNextPage endCursor }
    nodes {
      legacyResourceId name createdAt cancelledAt requiresShipping displayFulfillmentStatus displayFinancialStatus
      shippingAddress { name city provinceCode countryCodeV2 }
      shippingLine { title }
      fulfillments(first: 10) {
        id createdAt status displayStatus inTransitAt deliveredAt estimatedDeliveryAt
        trackingInfo { company number url }
        events(first: 1, reverse: true) { nodes { status happenedAt message } }
      }
    }
  }
}`

type order struct {
	ID               string     `json:"legacyResourceId"`
	Name             string     `json:"name"`
	CreatedAt        time.Time  `json:"createdAt"`
	CancelledAt      *time.Time `json:"cancelledAt"`
	RequiresShipping bool       `json:"requiresShipping"`
	Fulfillment      string     `json:"displayFulfillmentStatus"`
	Financial        string     `json:"displayFinancialStatus"`
	Address          *struct {
		Name     string `json:"name"`
		City     string `json:"city"`
		Province string `json:"provinceCode"`
		Country  string `json:"countryCodeV2"`
	} `json:"shippingAddress"`
	ShippingLine *struct {
		Title string `json:"title"`
	} `json:"shippingLine"`
	Fulfillments []struct {
		ID        string     `json:"id"`
		CreatedAt time.Time  `json:"createdAt"`
		Status    string     `json:"status"`
		Display   string     `json:"displayStatus"`
		InTransit *time.Time `json:"inTransitAt"`
		Delivered *time.Time `json:"deliveredAt"`
		Estimate  *time.Time `json:"estimatedDeliveryAt"`
		Tracking  []struct {
			Company string `json:"company"`
			Number  string `json:"number"`
			URL     string `json:"url"`
		} `json:"trackingInfo"`
		Events struct {
			Nodes []struct {
				Status  string    `json:"status"`
				At      time.Time `json:"happenedAt"`
				Message string    `json:"message"`
			} `json:"nodes"`
		} `json:"events"`
	} `json:"fulfillments"`
}

type page struct {
	Data struct {
		Orders *struct {
			PageInfo struct {
				More bool   `json:"hasNextPage"`
				End  string `json:"endCursor"`
			} `json:"pageInfo"`
			Nodes []order `json:"nodes"`
		} `json:"orders"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func (c *Client) page(ctx context.Context, after string) (page, error) {
	var out page
	vars := map[string]any{"q": "created_at:>='" + c.now().Add(-window).UTC().Format(time.RFC3339) + "'"}
	if after != "" {
		vars["after"] = after
	}
	body, _ := json.Marshal(map[string]any{"query": ordersQuery, "variables": vars})
	for try := 0; ; try++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return out, err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", c.base+"/admin/api/"+apiVersion+"/graphql.json", bytes.NewReader(body))
		if err != nil {
			return out, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Shopify-Access-Token", token)
		out = page{}
		status, err := c.do(req, &out)
		if status == 401 && try == 0 {
			c.mu.Lock()
			c.token = "" // Revoked early, so sign in once more.
			c.mu.Unlock()
			continue
		}
		if err != nil {
			return out, err
		}
		// A plan that hides customers' details returns the orders with those fields empty and an error for
		// each, which is still worth having. No orders at all is a failure.
		if out.Data.Orders == nil {
			if len(out.Errors) > 0 {
				return out, fmt.Errorf("Shopify refused: %.200s", out.Errors[0].Message)
			}
			return out, errors.New("Shopify sent no orders")
		}
		return out, nil
	}
}

// Fetch reads every order from the last 180 days as shipments.
func (c *Client) Fetch(ctx context.Context) ([]dash.Shipment, error) {
	list := []dash.Shipment{}
	after := ""
	for i := 0; i < maxPages; i++ {
		p, err := c.page(ctx, after)
		if err != nil {
			return nil, err
		}
		for _, o := range p.Data.Orders.Nodes {
			list = append(list, c.shipments(o)...)
		}
		if !p.Data.Orders.PageInfo.More {
			return list, nil
		}
		after = p.Data.Orders.PageInfo.End
	}
	return nil, errors.New("there are too many orders to read")
}

// countryFrom guesses from the postage name when Shopify hides the address.
func countryFrom(service string) string {
	s := strings.ToLower(service)
	switch {
	case strings.Contains(s, "international"):
		return ""
	case strings.Contains(s, "usa"):
		return "US"
	case s == "expedited parcel", s == "xpresspost", s == "priority", s == "regular parcel":
		return "CA"
	}
	return ""
}

func httpsOnly(u string) string {
	if strings.HasPrefix(u, "https://") && len(u) <= 2000 {
		return u
	}
	return ""
}

func (c *Client) shipments(o order) []dash.Shipment {
	if o.CancelledAt != nil || !o.RequiresShipping {
		return nil
	}
	base := dash.Shipment{Order: o.Name, OrderLink: "https://admin.shopify.com/store/" + c.cfg.AdminHandle + "/orders/" + url.PathEscape(o.ID)}
	if o.ShippingLine != nil {
		base.Service = o.ShippingLine.Title
	}
	if a := o.Address; a != nil {
		base.Name, base.Country = a.Name, a.Country
		var parts []string
		for _, p := range []string{a.City, a.Province, a.Country} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		base.Place = strings.Join(parts, ", ")
	} else {
		base.Country = countryFrom(base.Service)
	}
	var out []dash.Shipment
	switch o.Fulfillment {
	case "UNFULFILLED", "PARTIALLY_FULFILLED", "IN_PROGRESS", "ON_HOLD", "SCHEDULED", "OPEN", "PENDING_FULFILLMENT":
		if o.Financial == "PAID" || o.Financial == "PARTIALLY_REFUNDED" {
			x := base
			x.ID, x.Unshipped, x.Start = "o"+o.ID, true, o.CreatedAt
			out = append(out, x)
		}
	}
	for _, f := range o.Fulfillments {
		if f.Status != "SUCCESS" {
			continue
		}
		x := base
		x.ID = "f" + f.ID[strings.LastIndex(f.ID, "/")+1:]
		x.Raw, x.Start, x.InTransit, x.Delivered, x.Estimate = f.Display, f.CreatedAt, f.InTransit, f.Delivered, f.Estimate
		if len(f.Tracking) > 0 {
			t := f.Tracking[0]
			x.Carrier, x.Number, x.Link = t.Company, t.Number, httpsOnly(t.URL)
		}
		if n := f.Events.Nodes; len(n) > 0 && !strings.HasPrefix(n[0].Status, "LABEL") {
			at := n[0].At
			x.LastScan, x.LastScanAt = n[0].Message, &at
		}
		out = append(out, x)
	}
	return out
}

// Package dash keeps the AI dashboards: named, coloured boards that agents post notifications to, and the
// user's replies to them. It lives in the relay so every device sees the same boards, and the relay's event
// stream carries changes to every open app at once. Agents reach it through the dashboards MCP server on
// the home PC, never directly from the internet.
package dash

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Dashboard is one board, shown as a column.
type Dashboard struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Color       string    `json:"color"`
	Icon        string    `json:"icon,omitempty"`
	Sound       string    `json:"sound,omitempty"`
	Style       string    `json:"style,omitempty"`
	Order       int       `json:"order"`
	Muted       bool      `json:"muted,omitempty"`
	CreatedBy   string    `json:"created_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Field is one piece of key information shown on the card itself, such as "Order: #1042".
type Field struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Link  string `json:"link,omitempty"`
}

// Button is a reply the agent offers. Pressing it records the reply on the notification for the agent.
type Button struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Style string `json:"style,omitempty"` // primary, success, danger or neutral
	Reply string `json:"reply,omitempty"` // Text sent back to the agent, if not the label.
	// Detail turns the button into an action option: a full-width row with the label in bold and this
	// below it, such as what the agent will do or the draft it will send. Long text folds to a few lines.
	Detail  string `json:"detail,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
	// Resolve marks the notification done when pressed.
	Resolve bool `json:"resolve,omitempty"`
}

// Image is a picture attached to a notification, stored in the media folder.
type Image struct {
	Media   string `json:"media"`
	Caption string `json:"caption,omitempty"`
}

// Email is a copy of the original message, so the user needn't open their mail.
type Email struct {
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Cc      string `json:"cc,omitempty"`
	Subject string `json:"subject,omitempty"`
	Date    string `json:"date,omitempty"`
	Body    string `json:"body,omitempty"`
	HTML    string `json:"html,omitempty"` // Shown only in a sandboxed frame with scripts off.
	Link    string `json:"link,omitempty"`
	// Set in lists, where the text itself is left out.
	HasBody bool `json:"has_body,omitempty"`
	HasHTML bool `json:"has_html,omitempty"`
}

// Section is a titled block of extra detail, in Markdown.
type Section struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Entry is one message in a notification's conversation: the user's reply or the agent's follow-up.
type Entry struct {
	ID     string    `json:"id"`
	From   string    `json:"from"` // user or agent
	By     string    `json:"by"`   // the verified email
	Name   string    `json:"name,omitempty"`
	Button string    `json:"button,omitempty"`
	Label  string    `json:"label,omitempty"`
	Text   string    `json:"text,omitempty"`
	At     time.Time `json:"at"`
	// For the user's replies: when an agent said it had dealt with it.
	HandledBy string     `json:"handled_by,omitempty"`
	HandledAt *time.Time `json:"handled_at,omitempty"`
}

// Notification is one card.
type Notification struct {
	ID          string     `json:"id"`
	Dashboard   string     `json:"dashboard"`
	Key         string     `json:"key,omitempty"` // The agent's own ID for the thing, so a repeat updates the card.
	Title       string     `json:"title"`
	Subtitle    string     `json:"subtitle,omitempty"`
	Fields      []Field    `json:"fields,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	Summary     string     `json:"summary,omitempty"`
	Sections    []Section  `json:"sections,omitempty"`
	Email       *Email     `json:"email,omitempty"`
	Images      []Image    `json:"images,omitempty"`
	Link        string     `json:"link,omitempty"`
	LinkLabel   string     `json:"link_label,omitempty"`
	Buttons     []Button   `json:"buttons,omitempty"`
	AllowCustom bool       `json:"allow_custom"`
	Priority    string     `json:"priority"`
	Sound       string     `json:"sound,omitempty"`
	Style       string     `json:"style,omitempty"`
	Icon        string     `json:"icon,omitempty"`
	Silent      bool       `json:"silent,omitempty"`
	Status      string     `json:"status"`
	SnoozeUntil *time.Time `json:"snooze_until,omitempty"`
	Agent       string     `json:"agent"`
	AgentName   string     `json:"agent_name,omitempty"`
	Thread      []Entry    `json:"thread,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	SeenAt      *time.Time `json:"seen_at,omitempty"`
	ResolvedAt  *time.Time `json:"resolved_at,omitempty"`
	ResolvedBy  string     `json:"resolved_by,omitempty"`
	// Handoffs between agents: the inbox it is for, the inbox it came from, and any data for the receiver.
	Inbox string `json:"inbox,omitempty"`
	From  string `json:"from,omitempty"`
	Data  string `json:"data,omitempty"`
}

// Inbox is where agents leave handoffs for one project or agent. Wake says how a sender can wake it at once.
type Inbox struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// A Claude session to message, and a scheduled task to start, when a handoff arrives. Either may be empty.
	WakeSession string    `json:"wake_session,omitempty"`
	WakeTask    string    `json:"wake_task,omitempty"`
	WakeNote    string    `json:"wake_note,omitempty"`
	CreatedBy   string    `json:"created_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Sound is a named alert sound. Built-in ones are made by the app; the rest are uploaded files.
type Sound struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	BuiltIn   bool      `json:"built_in,omitempty"`
	Media     string    `json:"media,omitempty"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at,omitempty"`
}

// Style is a named look for a card.
type Style struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	BuiltIn    bool      `json:"built_in,omitempty"`
	Accent     string    `json:"accent,omitempty"`
	Background string    `json:"background,omitempty"`
	Icon       string    `json:"icon,omitempty"`
	Effect     string    `json:"effect,omitempty"` // none, pulse, glow or shake
	Banner     bool      `json:"banner,omitempty"` // A full-width coloured header.
	CreatedBy  string    `json:"created_by,omitempty"`
	CreatedAt  time.Time `json:"created_at,omitempty"`
}

// Limits keep one bad call from filling the disk or the screen.
const (
	maxDashboards    = 40
	maxNotifications = 5000
	maxTitle         = 200
	maxSubtitle      = 300
	maxFields        = 20
	maxFieldLabel    = 60
	maxFieldValue    = 2000
	maxTags          = 12
	maxSummary       = 20000
	maxSections      = 20
	maxSectionBody   = 50000
	maxEmailBody     = 500000
	maxEmailHTML     = 1500000
	maxImages        = 12
	maxButtons       = 8
	maxButtonLabel   = 80
	maxButtonDetail  = 2000
	maxReply         = 4000
	maxThread        = 200
	maxSounds        = 60
	maxStyles        = 60
	maxDescription   = 500
	maxLink          = 2000
	maxData          = 200000
	maxInboxes       = 60
)

var (
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	idRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

	Priorities  = []string{"low", "normal", "high", "urgent"}
	Statuses    = []string{"open", "done", "dismissed", "snoozed"}
	ButtonStyle = []string{"", "primary", "success", "danger", "neutral"}
	Effects     = []string{"", "none", "pulse", "glow", "shake"}
)

// BuiltInSounds are drawn by the app itself, so they need no files.
var BuiltInSounds = []Sound{
	{ID: "chime", Name: "Chime", BuiltIn: true},
	{ID: "ding", Name: "Ding", BuiltIn: true},
	{ID: "bell", Name: "Bell", BuiltIn: true},
	{ID: "pop", Name: "Pop", BuiltIn: true},
	{ID: "cash", Name: "Cash register", BuiltIn: true},
	{ID: "parcel", Name: "Parcel knock", BuiltIn: true},
	{ID: "alert", Name: "Alert", BuiltIn: true},
	{ID: "siren", Name: "Siren", BuiltIn: true},
	{ID: "soft", Name: "Soft", BuiltIn: true},
	{ID: "none", Name: "Silent", BuiltIn: true},
}

// BuiltInStyles are always there.
var BuiltInStyles = []Style{
	{ID: "default", Name: "Default", BuiltIn: true},
	{ID: "success", Name: "Success", BuiltIn: true, Accent: "#2f9e6e", Icon: "✅"},
	{ID: "warning", Name: "Warning", BuiltIn: true, Accent: "#e0a100", Icon: "⚠️", Effect: "glow"},
	{ID: "urgent", Name: "Urgent", BuiltIn: true, Accent: "#e5484d", Icon: "🚨", Effect: "pulse", Banner: true},
	{ID: "shipping", Name: "Shipping", BuiltIn: true, Accent: "#3b7ddd", Icon: "📦"},
	{ID: "customer", Name: "Customer", BuiltIn: true, Accent: "#8a6fd1", Icon: "💬"},
	{ID: "money", Name: "Money", BuiltIn: true, Accent: "#1f9d55", Icon: "💰"},
	{ID: "celebrate", Name: "Celebrate", BuiltIn: true, Accent: "#f76b15", Icon: "🎉", Effect: "glow", Banner: true},
	{ID: "quiet", Name: "Quiet", BuiltIn: true, Accent: "#8b8d98"},
}

func oneOf(v string, list []string) bool {
	for _, x := range list {
		if v == x {
			return true
		}
	}
	return false
}

func tidy(s string) string { return strings.TrimSpace(strings.ToValidUTF8(s, "")) }

func oneLine(s string) string { return strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ") }

func checkLen(what, s string, max int) error {
	if utf8.RuneCountInString(s) > max {
		return fmt.Errorf("%s is too long (at most %d characters)", what, max)
	}
	return nil
}

func checkLink(what, s string) error {
	if s == "" {
		return nil
	}
	if len(s) > maxLink || !(strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "mailto:")) {
		return fmt.Errorf("%s must be an http(s) or mailto link", what)
	}
	return nil
}

func checkIcon(s string) error {
	if utf8.RuneCountInString(s) > 16 {
		return errors.New("icon must be an emoji or a short icon name")
	}
	return nil
}

// slug makes a readable ID from a name: "Ski Club Rocky/Woody" becomes "ski-club-rocky-woody".
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
		if b.Len() >= 40 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// clean checks and normalises a notification an agent sent. Images are checked by the store, which
// knows what media exists.
func (n *Notification) clean() error {
	n.Title = oneLine(n.Title)
	if n.Title == "" {
		return errors.New("a notification needs a title")
	}
	n.Subtitle = oneLine(n.Subtitle)
	n.Summary = tidy(n.Summary)
	n.Key = oneLine(n.Key)
	n.From = oneLine(n.From)
	if err := checkLen("from", n.From, 80); err != nil {
		return err
	}
	if len(n.Data) > maxData {
		return errors.New("handoff data is too large (at most 200 KB)")
	}
	n.Data = strings.ToValidUTF8(n.Data, "")
	n.Icon = iconFor(oneLine(n.Icon))
	n.LinkLabel = oneLine(n.LinkLabel)
	for _, c := range []struct {
		what string
		s    string
		max  int
	}{{"title", n.Title, maxTitle}, {"subtitle", n.Subtitle, maxSubtitle}, {"summary", n.Summary, maxSummary},
		{"key", n.Key, 200}, {"link_label", n.LinkLabel, 60}} {
		if err := checkLen(c.what, c.s, c.max); err != nil {
			return err
		}
	}
	if err := checkLink("link", n.Link); err != nil {
		return err
	}
	if err := checkIcon(n.Icon); err != nil {
		return err
	}
	if n.Priority == "" {
		n.Priority = "normal"
	}
	if !oneOf(n.Priority, Priorities) {
		return fmt.Errorf("priority must be one of %s", strings.Join(Priorities, ", "))
	}
	if len(n.Fields) > maxFields {
		return fmt.Errorf("at most %d fields", maxFields)
	}
	fields := n.Fields[:0]
	for _, f := range n.Fields {
		f.Label, f.Value = oneLine(f.Label), tidy(f.Value)
		if f.Label == "" && f.Value == "" {
			continue
		}
		if err := checkLen("field label", f.Label, maxFieldLabel); err != nil {
			return err
		}
		if err := checkLen("field value", f.Value, maxFieldValue); err != nil {
			return err
		}
		if err := checkLink("field link", f.Link); err != nil {
			return err
		}
		fields = append(fields, f)
	}
	n.Fields = fields
	if len(n.Tags) > maxTags {
		return fmt.Errorf("at most %d tags", maxTags)
	}
	tags := n.Tags[:0]
	for _, t := range n.Tags {
		if t = oneLine(t); t != "" {
			if err := checkLen("tag", t, 40); err != nil {
				return err
			}
			tags = append(tags, t)
		}
	}
	n.Tags = tags
	if len(n.Sections) > maxSections {
		return fmt.Errorf("at most %d sections", maxSections)
	}
	for i := range n.Sections {
		n.Sections[i].Title = oneLine(n.Sections[i].Title)
		n.Sections[i].Body = tidy(n.Sections[i].Body)
		if err := checkLen("section title", n.Sections[i].Title, 120); err != nil {
			return err
		}
		if err := checkLen("section body", n.Sections[i].Body, maxSectionBody); err != nil {
			return err
		}
	}
	if e := n.Email; e != nil {
		for _, p := range []*string{&e.From, &e.To, &e.Cc, &e.Subject, &e.Date} {
			*p = oneLine(*p)
			if err := checkLen("email header", *p, 2000); err != nil {
				return err
			}
		}
		e.Body = strings.ToValidUTF8(e.Body, "")
		e.HTML = strings.ToValidUTF8(e.HTML, "")
		if len(e.Body) > maxEmailBody || len(e.HTML) > maxEmailHTML {
			return errors.New("the email copy is too large")
		}
		if err := checkLink("email link", e.Link); err != nil {
			return err
		}
		e.HasBody, e.HasHTML = false, false
		if *e == (Email{}) {
			n.Email = nil
		}
	}
	if len(n.Images) > maxImages {
		return fmt.Errorf("at most %d images", maxImages)
	}
	for i := range n.Images {
		n.Images[i].Caption = oneLine(n.Images[i].Caption)
		if err := checkLen("caption", n.Images[i].Caption, 300); err != nil {
			return err
		}
	}
	return cleanButtons(n)
}

func cleanButtons(n *Notification) error {
	if len(n.Buttons) > maxButtons {
		return fmt.Errorf("at most %d buttons", maxButtons)
	}
	seen := map[string]bool{}
	for i := range n.Buttons {
		b := &n.Buttons[i]
		b.Label = oneLine(b.Label)
		b.Reply = tidy(b.Reply)
		b.Detail = tidy(b.Detail)
		if err := checkLen("button detail", b.Detail, maxButtonDetail); err != nil {
			return err
		}
		if b.Label == "" {
			return errors.New("every button needs a label")
		}
		if err := checkLen("button label", b.Label, maxButtonLabel); err != nil {
			return err
		}
		if err := checkLen("button reply", b.Reply, maxReply); err != nil {
			return err
		}
		if !oneOf(b.Style, ButtonStyle) {
			return errors.New("button style must be primary, success, danger or neutral")
		}
		if b.ID == "" {
			b.ID = slug(b.Label)
			if b.ID == "" {
				b.ID = fmt.Sprintf("b%d", i+1)
			}
		}
		b.ID = strings.ToLower(b.ID)
		if !idRe.MatchString(b.ID) {
			return fmt.Errorf("button id %q must be lowercase letters, digits, - or _", b.ID)
		}
		for seen[b.ID] {
			b.ID = fmt.Sprintf("%s-%d", b.ID, i+1)
		}
		seen[b.ID] = true
	}
	return nil
}

// Card is what lists send: everything but the email copy's text, which can be large.
func (n *Notification) Card() Notification {
	c := *n
	if n.Email != nil {
		e := *n.Email
		e.HasBody, e.HasHTML = e.Body != "", e.HTML != ""
		e.Body, e.HTML = "", ""
		c.Email = &e
	}
	return c
}

// IsOpen is true for notifications still waiting on the user.
func (n *Notification) IsOpen(now time.Time) bool {
	switch n.Status {
	case "open":
		return true
	case "snoozed":
		return n.SnoozeUntil != nil && !now.Before(*n.SnoozeUntil)
	}
	return false
}

// iconNames turns the icon words agents often send ("package", "briefcase")
// into emoji, so every app shows a picture rather than the word.
var iconNames = map[string]string{
	"package": "📦", "box": "📦", "parcel": "📦", "shipping": "🚚", "truck": "🚚", "ship": "🚚",
	"briefcase": "💼", "work": "💼", "office": "🏢", "building": "🏢", "factory": "🏭",
	"mountain": "⛰️", "ski": "⛷️", "skier": "⛷️", "snow": "❄️", "snowflake": "❄️",
	"star": "⭐", "bingo": "🎱", "ball": "🎱", "game": "🎮", "gamepad": "🎮", "joystick": "🕹️", "arcade": "🕹️",
	"bell": "🔔", "alert": "🚨", "warning": "⚠️", "error": "❌", "check": "✅", "done": "✅", "success": "✅",
	"mail": "📧", "email": "📧", "inbox": "📥", "message": "💬", "chat": "💬", "customer": "💬", "user": "👤", "person": "👤", "people": "👥", "team": "👥",
	"money": "💰", "dollar": "💵", "cash": "💵", "cart": "🛒", "shop": "🛍️", "store": "🏪", "order": "🧾", "receipt": "🧾", "invoice": "🧾",
	"calendar": "📅", "clock": "⏰", "time": "⏰", "bolt": "⚡", "power": "⚡", "zap": "⚡", "lightning": "⚡", "plug": "🔌",
	"tool": "🔧", "tools": "🛠️", "wrench": "🔧", "gear": "⚙️", "settings": "⚙️", "code": "💻", "computer": "💻", "laptop": "💻", "bug": "🐞",
	"doc": "📄", "document": "📄", "file": "📄", "folder": "📁", "chart": "📊", "report": "📊", "book": "📘", "note": "📝",
	"handshake": "🤝", "handoff": "🤝", "robot": "🤖", "ai": "🤖", "agent": "🤖", "home": "🏠", "house": "🏠", "car": "🚗",
	"heart": "❤️", "fire": "🔥", "flag": "🚩", "pin": "📌", "trophy": "🏆", "medal": "🏅", "party": "🎉", "celebrate": "🎉", "gift": "🎁",
	"phone": "📱", "camera": "📷", "photo": "📷", "lock": "🔒", "key": "🔑", "search": "🔍", "light": "💡", "idea": "💡",
}

// iconFor maps a known icon word to its emoji and leaves anything else as given.
func iconFor(s string) string {
	if e, ok := iconNames[strings.ToLower(strings.TrimSpace(s))]; ok {
		return e
	}
	return s
}

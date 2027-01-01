// Package deps is what controllers are handed.
package deps

import (
	"database/sql"
	"github.com/drkgrntt/appkit/account"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/drkgrntt/appkit/httpx"
	"github.com/drkgrntt/appkit/oauth"
	"github.com/drkgrntt/appkit/usage"
	"github.com/google/uuid"

	"desk/internal/auth"
	"desk/internal/dates"
	"desk/internal/mail"
)

// Deps is shared by every controller. Use Now instead of time.Now so tests can
// control the clock.
type Deps struct {
	DB            *sql.DB
	Auth          *auth.Service
	Now           func() time.Time
	Location      *time.Location // the configured TIMEZONE; web requests use Zone
	SecureCookies bool
	Mail          mail.Sender // nil when email is off
	BaseURL       string      // for links in email and in setup instructions
	// AccessFormURL is the request-access form's URL. Empty means the page is off.
	AccessFormURL string
	// TurnstileSiteKey is the public key of the human check on that form.
	TurnstileSiteKey string
	// Tasks sends account email after the response has gone.
	Tasks *account.Tasks
	// OAuth keeps the connections made by signing in from an MCP client.
	OAuth oauth.Store
	// Usage counts which pages and MCP tools are used. main closes it.
	Usage *usage.Recorder
}

// Today is the current date where the user is.
func (d Deps) Today() dates.Date { return dates.Today(d.Now(), d.Location) }

// Zone is where the person making a web request is: the browser's zone, which
// app.js puts in the tz cookie, or else Location. The cookie is untrusted and
// is only ever handed to LoadLocation.
func (d Deps) Zone(c *fiber.Ctx) *time.Location {
	name := c.Cookies("tz")
	// LoadLocation reads "" as UTC and "Local" as the server's own zone.
	if name == "" || name == "Local" || len(name) > 64 {
		return d.Location
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return d.Location
	}
	return loc
}

// connections is sign-in for MCP clients. The demo account and org never
// connect one.
var connections = oauth.New(oauth.Options{
	Name: "desk", Orgs: true,
	BlockedUsers: []uuid.UUID{auth.DemoUserID},
	BlockedOrgs:  []uuid.UUID{auth.DemoOrgID},
})

// New wires the standard dependencies with the real clock.
func New(db *sql.DB, secureCookies bool, loc *time.Location) Deps {
	return Deps{DB: db, OAuth: connections, Usage: usage.New(db, usage.Options{Orgs: true}), Tasks: account.NewTasks(), Auth: auth.New(db), Now: time.Now, Mail: mail.FromEnv(), Location: loc, SecureCookies: secureCookies}
}

// ParseAccessFormURL returns raw if it is an absolute https URL. Anything else
// is logged and treated as unset, so a typo turns the page off instead of
// breaking it. The value itself is never logged.
func ParseAccessFormURL(raw string) string {
	if raw == "" {
		return ""
	}
	if !httpx.ValidFormURL(raw) {
		slog.Warn("ACCESS_FORM_URL is not an absolute https URL; request-access is off")
		return ""
	}
	return raw
}

// AccessFormOrigin is the scheme and host of a form URL that ParseAccessFormURL
// accepted. It is what the request-access page allows form posts to.
func AccessFormOrigin(formURL string) string {
	return httpx.FormOrigin(formURL)
}

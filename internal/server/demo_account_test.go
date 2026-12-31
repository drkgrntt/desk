package server_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"desk/internal/apperr"
	"desk/internal/auth"
	"desk/internal/board"
	"desk/internal/orgctx"
)

// The demo login is shared, so whoever holds it can't change its password.
func TestTheDemoPasswordCannotBeChanged(t *testing.T) {
	app, d := newApp(t)
	ctx := context.Background()
	const demo = "de300000-0000-4000-8000-000000000002"
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := d.DB.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, email, password_hash) VALUES ($1, 'demo@example.com', '!')`, demo)
	const org = "de300000-0000-4000-8000-000000000001"
	exec(`INSERT INTO orgs (id, name) VALUES ($1, 'Demo')`, org)
	exec(`INSERT INTO memberships (user_id, org_id, role) VALUES ($1, $2, 'member')`, demo, org)
	if err := d.Auth.SetPassword(ctx, "demo@example.com", "password123"); err != nil {
		t.Fatal(err)
	}
	res := logIn(t, app, "demo@example.com", "password123")
	cookie := cookieFrom(res).Value

	if _, page := do(t, app, "GET", "/account", opts{cookie: cookie}); strings.Contains(page, "current_password") {
		t.Error("the demo account is offered the password form")
	}
	res, _ = do(t, app, "POST", "/account", opts{cookie: cookie, form: accountForm("password123", "new-password-1", "new-password-1")})
	if res.StatusCode != 403 {
		t.Errorf("changing the demo password: %d, want 403", res.StatusCode)
	}
	if _, err := d.Auth.Authenticate(ctx, "demo@example.com", "password123"); err != nil {
		t.Errorf("the demo password changed: %v", err)
	}
}

// The service holds the lock too, so no other caller can get round it.
func TestTheDemoPasswordIsLockedInTheService(t *testing.T) {
	_, d := newApp(t)
	ctx := context.Background()
	if _, err := d.DB.ExecContext(ctx,
		`INSERT INTO users (id, email, password_hash) VALUES ($1, 'demo@example.com', '!')`, auth.DemoUserID); err != nil {
		t.Fatal(err)
	}
	if err := d.Auth.SetPassword(ctx, "demo@example.com", "password123"); err != nil {
		t.Fatal(err)
	}
	err := d.Auth.ChangePassword(ctx, auth.DemoUserID, "password123", "new-password-1")
	if msg, ok := apperr.Message(err); !ok || !strings.Contains(msg, "demo account") {
		t.Errorf("changing the demo password: %v", err)
	}
	if _, err := d.Auth.Authenticate(ctx, "demo@example.com", "password123"); err != nil {
		t.Errorf("the demo password changed: %v", err)
	}
}

// Visitors share the demo, so nothing done there sends email, though replies
// are still recorded.
func TestTheDemoOrgSendsNoEmail(t *testing.T) {
	f := setup(t)
	const org = "de300000-0000-4000-8000-000000000001"
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.d.DB.ExecContext(context.Background(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, name) VALUES ($1, 'Demo')`, org)
	user, err := f.d.Auth.UserByEmail(context.Background(), "a@b.co")
	if err != nil {
		t.Fatal(err)
	}
	// An owner, so that a new message has somebody to be emailed to.
	exec(`INSERT INTO memberships (user_id, org_id, role) VALUES ($1, $2, 'owner')`, user, org)
	exec(`UPDATE sessions SET org_id = $1 WHERE user_id = $2`, org, user)
	ctx := orgctx.With(context.Background(), uuid.MustParse(org))
	p, err := board.CreateProject(ctx, f.d.DB, "Bakery orders", board.Types)
	if err != nil {
		t.Fatal(err)
	}

	sender := f.enter(p, "stranger@example.com")
	if code, _ := f.as(sender, "POST", "/f/"+p.ID.String(), url.Values{"type": {"bug"}, "body": {"Broken"}}); code != 303 {
		t.Fatalf("submit: %d", code)
	}
	items, err := board.List(ctx, f.d.DB, board.Filter{ProjectID: p.ID})
	if err != nil || len(items) != 1 {
		t.Fatalf("items: %d %v", len(items), err)
	}
	item := "/items/" + items[0].ID.String()
	if code, _ := f.team("POST", item+"/comments", url.Values{"kind": {"reply"}, "body": {"A visitor's words"}}); code != 303 {
		t.Fatalf("reply: %d", code)
	}
	if code, _ := f.as(sender, "POST", "/f/"+p.ID.String()+item+"/reply", url.Values{"body": {"Thanks"}}); code != 303 {
		t.Fatalf("sender reply: %d", code)
	}
	if _, page := f.team("GET", item, nil); !strings.Contains(page, "visitor&#39;s words") {
		t.Error("the reply was not recorded")
	}

	time.Sleep(300 * time.Millisecond) // sending is in the background
	f.mail.mu.Lock()
	defer f.mail.mu.Unlock()
	for _, m := range f.mail.sent {
		t.Errorf("the demo org sent mail to %s: %s", m.To, m.Subject)
	}
}

package server_test

import (
	"context"
	"strings"
	"testing"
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

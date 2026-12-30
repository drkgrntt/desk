package server_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"desk/internal/auth"
	"desk/internal/orgctx"
	"desk/internal/server"
	"desk/internal/server/deps"
	"desk/internal/server/middleware"
	"desk/internal/testutil"
)

const base = "https://desk.test"

func newApp(t *testing.T) (*fiber.App, deps.Deps) {
	t.Helper()
	d := deps.New(testutil.NewDB(t), true, time.UTC)
	app, err := server.New(d, base)
	if err != nil {
		t.Fatal(err)
	}
	return app, d
}

type opts struct {
	form    url.Values
	headers map[string]string
	cookie  string
}

func do(t *testing.T, app *fiber.App, method, path string, o opts) (*http.Response, string) {
	t.Helper()
	var body io.Reader
	if o.form != nil {
		body = strings.NewReader(o.form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if o.form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if method != "GET" && method != "HEAD" {
		req.Header.Set("Origin", base)
	}
	for k, v := range o.headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	if o.cookie != "" {
		req.AddCookie(&http.Cookie{Name: middleware.CookieName, Value: o.cookie})
	}
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func cookieFrom(res *http.Response) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == middleware.CookieName {
			return c
		}
	}
	return nil
}

// addLogin makes the account a@b.co with no org.
func addLogin(t *testing.T, d deps.Deps) url.Values {
	t.Helper()
	if _, err := d.Auth.CreateUser(context.Background(), "a@b.co", "password123"); err != nil {
		t.Fatal(err)
	}
	return url.Values{"email": {"a@b.co"}, "password": {"password123"}}
}

// addUser makes a@b.co the owner of a new org, and returns the login form. The
// org is the one testOrg returns.
func addUser(t *testing.T, d deps.Deps) url.Values {
	t.Helper()
	ctx := context.Background()
	form := addLogin(t, d)
	org := ensureOrg(t, d)
	user, err := d.Auth.UserByEmail(ctx, "a@b.co")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Auth.AddMember(ctx, user, org, auth.RoleOwner); err != nil {
		t.Fatal(err)
	}
	return form
}

// ensureOrg returns the test org, making it the first time.
func ensureOrg(t *testing.T, d deps.Deps) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := d.DB.QueryRow(`SELECT id FROM orgs WHERE name = 'Test Org'`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		id, err = d.Auth.CreateOrg(context.Background(), "Test Org")
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// testOrg is the test org as a context, for calling services directly.
func testOrg(t *testing.T, d deps.Deps) context.Context {
	t.Helper()
	return orgctx.With(context.Background(), ensureOrg(t, d))
}

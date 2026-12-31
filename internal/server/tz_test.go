package server_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"desk/internal/board"
	"desk/internal/server/middleware"
)

func TestTimesShowInTheBrowsersZone(t *testing.T) {
	// The configured zone is not UTC, so falling back to UTC would show.
	chicago, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatal(err)
	}
	f := setupIn(t, chicago)

	// 03:00 UTC on New Year's Day: still Dec 31 in Chicago, already Jan 1 in Tokyo.
	at := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)

	item, err := board.Submit(f.ctx, f.d.DB, f.project, "bug", "hi", "", "ann@x.test", "", f.d.Now())
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := f.team("POST", "/items/"+item.ID.String()+"/comments", url.Values{"kind": {"reply"}, "body": {"hello"}}); code != 303 {
		t.Fatalf("reply: %d", code)
	}
	if code, _ := f.team("POST", "/tokens", url.Values{"name": {"t"}}); code != 200 {
		t.Fatalf("token: %d", code)
	}
	for _, q := range []string{
		`UPDATE items SET created_at = $1`,
		`UPDATE comments SET created_at = $1`,
		`UPDATE memberships SET created_at = $1`,
		`UPDATE api_tokens SET last_used_at = $1`,
	} {
		if _, err := f.d.DB.Exec(q, at); err != nil {
			t.Fatal(err)
		}
	}

	ann := f.enter(f.project, "ann@x.test")
	home := "/f/" + f.project.ID.String() + "/items/" + item.ID.String()

	// get loads a page as the team or the sender, with tz as the zone cookie.
	get := func(path, tz string) string {
		t.Helper()
		who := middleware.CookieName + "=" + f.cookie
		if strings.HasPrefix(path, "/f/") {
			who = ann.Name + "=" + ann.Value
		}
		if tz != "-" {
			who += "; tz=" + tz
		}
		o := opts{headers: map[string]string{"Cookie": who}}
		res, page := do(t, f.app, "GET", path, o)
		if res.StatusCode != 200 {
			t.Fatalf("%s with tz %q: %d", path, tz, res.StatusCode)
		}
		return page
	}

	pages := []struct {
		path, configured, tokyo string
		times                   int // how many timestamps the page shows
	}{
		{"/items/" + item.ID.String(), "Dec 31, 9:00 PM", "Jan 1, 12:00 PM", 2},
		{home, "Dec 31, 9:00 PM", "Jan 1, 12:00 PM", 2},
		{"/members", "joined 2025-12-31", "joined 2026-01-01", 1},
		{"/tokens", "2025-12-31 21:00", "2026-01-01 12:00", 1},
	}
	for _, p := range pages {
		if page := get(p.path, "Asia/Tokyo"); strings.Count(page, p.tokyo) != p.times {
			t.Errorf("%s: want %d of %q in the browser's zone", p.path, p.times, p.tokyo)
		}
		for name, tz := range map[string]string{
			"no cookie": "-",
			"empty":     "",
			"Local":     "Local",
			"unknown":   "Mars/Olympus",
			"traversal": "../../etc/passwd",
			"too long":  strings.Repeat("a", 65),
			"markup":    "<script>",
		} {
			page := get(p.path, tz)
			if strings.Count(page, p.configured) != p.times {
				t.Errorf("%s, %s: want %d of %q in the configured zone", p.path, name, p.times, p.configured)
			}
		}
	}
}

func TestTheScriptSendsTheBrowsersZone(t *testing.T) {
	f := setup(t)
	code, js := f.as(nil, "GET", "/static/js/app.js", nil)
	for _, want := range []string{"resolvedOptions().timeZone", "tz=", "path=/", "SameSite=Lax", "max-age=31536000", "Secure"} {
		if code != 200 || !strings.Contains(js, want) {
			t.Errorf("app.js is missing %q", want)
		}
	}
}

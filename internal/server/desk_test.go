package server_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"desk/internal/apitokens"
	"desk/internal/auth"
	"desk/internal/board"
	"desk/internal/mail"
	"desk/internal/orgctx"
	"desk/internal/sender"
	"desk/internal/server"
	"desk/internal/server/deps"
	"desk/internal/testutil"
)

type outbox struct {
	mu   sync.Mutex
	sent []mail.Message
}

func (o *outbox) Send(_ context.Context, m mail.Message) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, m)
	return nil
}

// wait returns the first message to addr, since sending is in the background.
func (o *outbox) wait(t *testing.T, addr string) mail.Message {
	t.Helper()
	for range 200 {
		o.mu.Lock()
		for _, m := range o.sent {
			if m.To == addr {
				o.mu.Unlock()
				return m
			}
		}
		o.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no mail to %s", addr)
	return mail.Message{}
}

type fixture struct {
	t       *testing.T
	app     *fiber.App
	d       deps.Deps
	mail    *outbox
	cookie  string
	ctx     context.Context
	project board.Project
}

func setup(t *testing.T) fixture {
	t.Helper()
	return setupIn(t, time.UTC)
}

// setupIn is setup with loc as the configured TIMEZONE.
func setupIn(t *testing.T, loc *time.Location) fixture {
	t.Helper()
	d := deps.New(testutil.NewDB(t), true, loc)
	box := &outbox{}
	d.Mail = box
	app, err := server.New(d, base)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := do(t, app, "POST", "/login", opts{form: addUser(t, d)})
	f := fixture{t: t, app: app, d: d, mail: box, cookie: cookieFrom(res).Value, ctx: testOrg(t, d)}
	if f.project, err = board.CreateProject(f.ctx, d.DB, "job tracker", board.Types); err != nil {
		t.Fatal(err)
	}
	return f
}

// otherOrg is a second org with an owner, a project and one note-bearing item.
func (f fixture) otherOrg() (context.Context, board.Project, board.Item) {
	f.t.Helper()
	id, err := f.d.Auth.CreateOrg(context.Background(), "Other Org")
	if err != nil {
		f.t.Fatal(err)
	}
	ctx := orgctx.With(context.Background(), id)
	p, err := board.CreateProject(ctx, f.d.DB, "Other app", board.Types)
	if err != nil {
		f.t.Fatal(err)
	}
	i, err := board.Submit(ctx, f.d.DB, p, "bug", "Other org secret", "", "a@x.test", "", f.d.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	return ctx, p, i
}

// enter follows the app's button and returns the sender's cookie.
func (f fixture) enter(p board.Project, email string) *http.Cookie {
	f.t.Helper()
	tok, err := sender.Seal(p.Secret, sender.PurposeEnter, sender.Identity{Email: email, Expires: f.d.Now().Add(time.Minute)})
	if err != nil {
		f.t.Fatal(err)
	}
	res, _ := do(f.t, f.app, "GET", "/f/"+p.ID.String()+"/enter?t="+tok, opts{})
	if res.StatusCode != 303 || len(res.Cookies()) != 1 {
		f.t.Fatalf("enter: %d, %d cookies", res.StatusCode, len(res.Cookies()))
	}
	return res.Cookies()[0]
}

func (f fixture) as(c *http.Cookie, method, path string, form url.Values) (int, string) {
	f.t.Helper()
	o := opts{form: form, headers: map[string]string{}}
	if c != nil {
		o.headers["Cookie"] = c.Name + "=" + c.Value
	}
	res, body := do(f.t, f.app, method, path, o)
	return res.StatusCode, body
}

func (f fixture) team(method, path string, form url.Values) (int, string) {
	f.t.Helper()
	res, body := do(f.t, f.app, method, path, opts{form: form, cookie: f.cookie})
	return res.StatusCode, body
}

func TestSignedOutSeesNothing(t *testing.T) {
	f := setup(t)
	for _, path := range []string{"/", "/inbox", "/done", "/later", "/wontdo", "/projects", "/tokens", "/members", "/items/" + uuid.NewString()} {
		if code, _ := f.as(nil, "GET", path, nil); code != 303 {
			t.Errorf("GET %s = %d, want a redirect to login", path, code)
		}
	}
	if code, _ := f.as(nil, "GET", "/f/"+f.project.ID.String(), nil); code != 401 {
		t.Errorf("sender page without a token = %d", code)
	}
}

func TestBadTokensAreRefused(t *testing.T) {
	f := setup(t)
	seal := func(secret, purpose string, ttl time.Duration) string {
		tok, _ := sender.Seal(secret, purpose, sender.Identity{Email: "a@x.test", Expires: f.d.Now().Add(ttl)})
		return tok
	}
	base := "/f/" + f.project.ID.String() + "/enter?t="
	for name, tok := range map[string]string{
		"empty":        "",
		"wrong secret": seal("nope", sender.PurposeEnter, time.Minute),
		"expired":      seal(f.project.Secret, sender.PurposeEnter, -time.Minute),
		"wrong kind":   seal(f.project.Secret, sender.PurposeSession, time.Minute),
	} {
		if code, _ := f.as(nil, "GET", base+tok, nil); code != 401 {
			t.Errorf("%s: %d", name, code)
		}
	}
}

func TestSenderSeesOnlyTheirOwnPublicThings(t *testing.T) {
	f := setup(t)
	ann := f.enter(f.project, "ann@x.test")
	home := "/f/" + f.project.ID.String()

	if code, _ := f.as(ann, "POST", home, url.Values{"type": {"bug"}, "body": {"Export is broken"}}); code != 303 {
		t.Fatalf("send: %d", code)
	}
	f.mail.wait(t, "a@b.co")
	items, _ := board.List(f.ctx, f.d.DB, board.Filter{Status: "inbox"})
	if len(items) != 1 || items[0].ReporterEmail != "ann@x.test" {
		t.Fatalf("inbox = %+v", items)
	}
	item := items[0].ID.String()
	if _, err := board.CreateTask(f.ctx, f.d.DB, f.project.ID, "My private task", ""); err != nil {
		t.Fatal(err)
	}
	f.team("POST", "/items/"+item+"/comments", url.Values{"kind": {"note"}, "body": {"INTERNAL NOTE"}})
	f.team("POST", "/items/"+item+"/comments", url.Values{"kind": {"reply"}, "body": {"Fix is coming"}})
	f.team("POST", "/items/"+item+"/status", url.Values{"status": {"doing"}})
	if m := f.mail.wait(t, "ann@x.test"); !strings.Contains(m.Text, "Fix is coming") || strings.Contains(m.Text, "INTERNAL") {
		t.Errorf("reply mail: %q", m.Text)
	}

	_, list := f.as(ann, "GET", home, nil)
	code, page := f.as(ann, "GET", home+"/items/"+item, nil)
	if code != 200 || !strings.Contains(page, "Fix is coming") || !strings.Contains(page, "In progress") {
		t.Errorf("own item: %d %s", code, page)
	}
	for _, hidden := range []string{"INTERNAL NOTE", "My private task", "To do to Doing", "a@b.co"} {
		if strings.Contains(list+page, hidden) {
			t.Errorf("sender saw %q", hidden)
		}
	}

	bob := f.enter(f.project, "bob@x.test")
	if _, body := f.as(bob, "GET", home, nil); strings.Contains(body, "Export is broken") {
		t.Error("another sender's item is listed")
	}
	if code, _ := f.as(bob, "GET", home+"/items/"+item, nil); code != 404 {
		t.Errorf("another sender's item: %d", code)
	}
	if code, _ := f.as(bob, "POST", home+"/items/"+item+"/reply", url.Values{"body": {"hi"}}); code != 404 {
		t.Errorf("replying to another sender's item: %d", code)
	}
}

func TestAnotherOrgIsInvisible(t *testing.T) {
	f := setup(t)
	other, p, i := f.otherOrg()
	id := i.ID.String()
	for _, path := range []string{"/", "/inbox", "/projects"} {
		if _, body := f.team("GET", path, nil); strings.Contains(body, "Other org secret") || strings.Contains(body, "Other app") {
			t.Errorf("%s shows another org", path)
		}
	}
	for _, c := range []struct {
		method, path string
		form         url.Values
	}{
		{"GET", "/items/" + id, nil},
		{"POST", "/items/" + id + "/status", url.Values{"status": {"done"}}},
		{"POST", "/items/" + id + "/comments", url.Values{"kind": {"reply"}, "body": {"x"}}},
		{"POST", "/items", url.Values{"project_id": {p.ID.String()}, "title": {"x"}}},
	} {
		if code, _ := f.team(c.method, c.path, c.form); code != 404 {
			t.Errorf("%s %s = %d", c.method, c.path, code)
		}
	}
	// A token for this org's project opens nothing in the other's.
	mine := f.enter(f.project, "a@x.test")
	mine.Path = ""
	if code, _ := f.as(mine, "GET", "/f/"+p.ID.String()+"/items/"+id, nil); code != 401 {
		t.Errorf("sender cookie crossed projects: %d", code)
	}
	if code, _ := f.as(mine, "GET", "/f/"+f.project.ID.String()+"/items/"+id, nil); code != 404 {
		t.Errorf("item from another org under my project: %d", code)
	}
	got, err := board.Get(other, f.d.DB, i.ID)
	history, _ := board.History(other, f.d.DB, i.ID, false)
	if err != nil || got.Status != "inbox" || len(history) != 0 {
		t.Errorf("the other org's item changed: %+v %v %v", got, history, err)
	}
}

func TestSenderHourlyCap(t *testing.T) {
	f := setup(t)
	for n := range 21 {
		_, err := board.Submit(f.ctx, f.d.DB, f.project, "bug", "again", "", "a@x.test", "", f.d.Now())
		if (err != nil) != (n == 20) {
			t.Fatalf("message %d: %v", n+1, err)
		}
	}
}

func TestOnlyOwnersSeeSecretsAndMakeProjects(t *testing.T) {
	f := setup(t)
	user, _ := f.d.Auth.UserByEmail(context.Background(), "a@b.co")
	if _, body := f.team("GET", "/projects", nil); !strings.Contains(body, f.project.Secret) {
		t.Error("the owner can't see the secret")
	}
	org, _ := orgctx.From(f.ctx)
	if _, err := f.d.DB.Exec(`UPDATE memberships SET role = $1 WHERE user_id = $2 AND org_id = $3`, auth.RoleMember, user, org); err != nil {
		t.Fatal(err)
	}
	if _, body := f.team("GET", "/projects", nil); strings.Contains(body, f.project.Secret) {
		t.Error("a member saw the secret")
	}
	if code, _ := f.team("POST", "/projects", url.Values{"name": {"x"}, "type_bug": {"1"}}); code != 403 {
		t.Errorf("member made a project: %d", code)
	}
}

func TestMCPTokenKinds(t *testing.T) {
	f := setup(t)
	user, _ := f.d.Auth.UserByEmail(context.Background(), "a@b.co")
	read, err := apitokens.Create(f.ctx, f.d.DB, "r", false, user)
	if err != nil {
		t.Fatal(err)
	}
	write, _ := apitokens.Create(f.ctx, f.d.DB, "w", true, user)
	call := func(token, body string) (int, string) {
		req, _ := http.NewRequest("POST", base+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := f.app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		buf, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(buf)
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if code, _ := call("", list); code != 401 {
		t.Errorf("no token: %d", code)
	}
	if _, body := call(read, list); !strings.Contains(body, "list_items") || strings.Contains(body, "set_status") {
		t.Errorf("read token tools: %s", body)
	}
	// Feedback is outsiders' text, so MCP gets no way to send anything out.
	mine, err := board.Submit(f.ctx, f.d.DB, f.project, "bug", "hi", "", "ann@x.test", "", f.d.Now())
	if err != nil {
		t.Fatal(err)
	}
	call(write, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"add_note","arguments":{"id":"`+mine.ID.String()+`","body":"n","public":true}}}`)
	if h, _ := board.History(f.ctx, f.d.DB, mine.ID, true); len(h) != 0 {
		t.Errorf("MCP made a public reply: %+v", h)
	}
	_, _, i := f.otherOrg()
	_, body := call(write, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_item","arguments":{"id":"`+i.ID.String()+`"}}}`)
	if strings.Contains(body, "Other org secret") || !strings.Contains(body, "not found") {
		t.Errorf("another org's item over MCP: %s", body)
	}
}

func TestEnterLinkWorksOnce(t *testing.T) {
	f := setup(t)
	tok, _ := sender.Seal(f.project.Secret, sender.PurposeEnter, sender.Identity{Email: "a@x.test", Expires: f.d.Now().Add(time.Minute)})
	path := "/f/" + f.project.ID.String() + "/enter?t=" + tok
	if code, _ := f.as(nil, "GET", path, nil); code != 303 {
		t.Fatalf("first use: %d", code)
	}
	if code, _ := f.as(nil, "GET", path, nil); code != 401 {
		t.Errorf("second use: %d", code)
	}
}

func TestRotatingASecretEndsSenderSessions(t *testing.T) {
	f := setup(t)
	_, other, _ := f.otherOrg()
	cookie := f.enter(f.project, "a@x.test")
	cookie.Path = ""
	if code, _ := f.team("POST", "/projects/"+other.ID.String()+"/rotate", url.Values{}); code != 404 {
		t.Errorf("rotating another org's secret: %d", code)
	}
	if code, _ := f.team("POST", "/projects/"+f.project.ID.String()+"/rotate", url.Values{}); code != 303 {
		t.Fatalf("rotate: %d", code)
	}
	if code, _ := f.as(cookie, "GET", "/f/"+f.project.ID.String(), nil); code != 401 {
		t.Errorf("old session still works: %d", code)
	}
}

func TestCapsHoldUnderParallelSendsAndHistoryKeepsTheNewest(t *testing.T) {
	f := setup(t)
	var wg sync.WaitGroup
	var ok atomic.Int32
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := board.Submit(f.ctx, f.d.DB, f.project, "bug", "x", "", "a@x.test", "", f.d.Now()); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 20 {
		t.Errorf("parallel sends let %d through, want 20", ok.Load())
	}
	items, _ := board.List(f.ctx, f.d.DB, board.Filter{Status: "inbox"})
	for n := range 205 {
		if _, err := board.AddComment(f.ctx, f.d.DB, items[0].ID, fmt.Sprint("note ", n), "me", false); err != nil {
			t.Fatal(err)
		}
	}
	h, _ := board.History(f.ctx, f.d.DB, items[0].ID, false)
	if len(h) != 200 || h[199].Body != "note 204" {
		t.Errorf("history: %d, last %q", len(h), h[len(h)-1].Body)
	}
}

func TestOldDoneItemsLeaveTheBoard(t *testing.T) {
	f := setup(t)
	for title, days := range map[string]int{"Old finished": 31, "New finished": 29, "Old open": 31} {
		id, err := board.CreateTask(f.ctx, f.d.DB, f.project.ID, title, "")
		if err != nil {
			t.Fatal(err)
		}
		if title != "Old open" {
			if err := board.SetStatus(f.ctx, f.d.DB, id, "done", "me"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := f.d.DB.Exec(`UPDATE items SET updated_at = $2 WHERE id = $1`, id, f.d.Now().AddDate(0, 0, -days)); err != nil {
			t.Fatal(err)
		}
	}
	_, home := f.team("GET", "/", nil)
	for title, want := range map[string]bool{"Old finished": false, "New finished": true, "Old open": true} {
		if strings.Contains(home, title) != want {
			t.Errorf("board shows %q = %v, want %v", title, !want, want)
		}
	}
	if _, all := f.team("GET", "/done", nil); !strings.Contains(all, "Old finished") || !strings.Contains(all, "New finished") || strings.Contains(all, "Old open") {
		t.Error("/done should list every done item and nothing else")
	}
}

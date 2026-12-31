package server_test

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"desk/internal/auth"
	"desk/internal/board"
	"desk/internal/orgctx"
)

// tag is the first opening tag on the page that has the attribute attr.
func tag(page, attr string) string {
	for _, t := range regexp.MustCompile(`<[a-z][^>]*>`).FindAllString(page, -1) {
		if strings.Contains(t, attr) {
			return t
		}
	}
	return ""
}

func (f fixture) demoteToMember() {
	f.t.Helper()
	user, err := f.d.Auth.UserByEmail(context.Background(), "a@b.co")
	if err != nil {
		f.t.Fatal(err)
	}
	org, _ := orgctx.From(f.ctx)
	if _, err := f.d.DB.Exec(`UPDATE memberships SET role = $1 WHERE user_id = $2 AND org_id = $3`, auth.RoleMember, user, org); err != nil {
		f.t.Fatal(err)
	}
}

func TestRejectedFormsKeepWhatWasTyped(t *testing.T) {
	f := setup(t)

	t.Run("new task", func(t *testing.T) {
		second, err := board.CreateProject(f.ctx, f.d.DB, "zebra app", board.Types)
		if err != nil {
			t.Fatal(err)
		}
		code, page := f.team("POST", "/items", url.Values{"project_id": {second.ID.String()}, "title": {"  "}, "body": {"long details"}})
		if code != 422 || !strings.Contains(page, ">long details</textarea>") {
			t.Errorf("details lost: %d", code)
		}
		if !strings.Contains(tag(page, `value="`+second.ID.String()+`"`), "selected") {
			t.Error("chosen project lost")
		}
		code, page = f.team("POST", "/items", url.Values{"project_id": {f.project.ID.String()}, "title": {"Kept title"}, "body": {strings.Repeat("x", 5001)}})
		if code != 422 || !strings.Contains(tag(page, `id="title"`), `value="Kept title"`) {
			t.Errorf("title lost: %d", code)
		}
	})

	t.Run("note", func(t *testing.T) {
		id, err := board.CreateTask(f.ctx, f.d.DB, f.project.ID, "task", "")
		if err != nil {
			t.Fatal(err)
		}
		long := strings.Repeat("n", 5001)
		code, page := f.team("POST", "/items/"+id.String()+"/comments", url.Values{"kind": {"note"}, "body": {long}})
		if code != 422 || !strings.Contains(page, ">"+long+"</textarea>") {
			t.Errorf("note lost: %d", code)
		}
	})

	t.Run("new project", func(t *testing.T) {
		code, page := f.team("POST", "/projects", url.Values{"name": {"Kept name"}})
		if code != 422 || !strings.Contains(tag(page, `id="name"`), `value="Kept name"`) {
			t.Errorf("name lost: %d", code)
		}
		if strings.Contains(tag(page, `name="type_bug"`), "checked") {
			t.Error("unchecked type came back checked")
		}
		code, page = f.team("POST", "/projects", url.Values{"name": {""}, "type_idea": {"1"}})
		if code != 422 || !strings.Contains(tag(page, `name="type_idea"`), "checked") || strings.Contains(tag(page, `name="type_bug"`), "checked") {
			t.Errorf("types lost: %d", code)
		}
		if _, page = f.team("GET", "/projects", nil); !strings.Contains(tag(page, `name="type_bug"`), "checked") {
			t.Error("a new form should have every type checked")
		}
	})

	t.Run("sender", func(t *testing.T) {
		ann := f.enter(f.project, "ann@x.test")
		home := "/f/" + f.project.ID.String()
		long := strings.Repeat("s", 5001)
		code, page := f.as(ann, "POST", home, url.Values{"type": {"idea"}, "body": {long}})
		if code != 422 || !strings.Contains(page, ">"+long+"</textarea>") {
			t.Errorf("feedback lost: %d", code)
		}
		if !strings.Contains(tag(page, `value="idea"`), "selected") {
			t.Error("chosen type lost")
		}
		i, err := board.Submit(f.ctx, f.d.DB, f.project, "bug", "hi", "", "ann@x.test", "", f.d.Now())
		if err != nil {
			t.Fatal(err)
		}
		code, page = f.as(ann, "POST", home+"/items/"+i.ID.String()+"/reply", url.Values{"body": {long}})
		if code != 422 || !strings.Contains(page, ">"+long+"</textarea>") {
			t.Errorf("reply lost: %d", code)
		}
	})
}

func TestMainFieldHasFocus(t *testing.T) {
	f := setup(t)
	focused := func(page, id string) bool { return strings.Contains(tag(page, `id="`+id+`"`), "autofocus") }

	_, page := f.as(nil, "GET", "/login", nil)
	if !focused(page, "email") || focused(page, "password") {
		t.Error("login should start on the email")
	}
	_, page = f.as(nil, "POST", "/login", url.Values{"email": {"a@b.co"}, "password": {"wrong"}})
	if focused(page, "email") || !focused(page, "password") {
		t.Error("after a wrong password, start on the password")
	}

	ann := f.enter(f.project, "ann@x.test")
	home := "/f/" + f.project.ID.String()
	if _, page = f.as(ann, "GET", home, nil); !focused(page, "body") {
		t.Error("sender form should start on the message")
	}
	if _, page = f.as(ann, "GET", home+"?sent=1", nil); focused(page, "body") {
		t.Error("no focus jump over the thank-you")
	}

	// Lists with rows keep the reader at the top; empty ones start on the form.
	if _, page = f.team("GET", "/projects", nil); focused(page, "name") {
		t.Error("projects list should not jump to the form")
	}
	if _, page = f.team("GET", "/tokens", nil); !focused(page, "name") {
		t.Error("an empty tokens page should start on the name")
	}
	if _, page = f.team("POST", "/tokens", url.Values{"name": {"t"}}); focused(page, "name") {
		t.Error("tokens list should not jump to the form")
	}
	if _, err := f.d.DB.Exec(`DELETE FROM projects`); err != nil {
		t.Fatal(err)
	}
	if _, page = f.team("GET", "/projects", nil); !focused(page, "name") {
		t.Error("an empty projects page should start on the name")
	}
}

func TestANewSecretAsksFirst(t *testing.T) {
	f := setup(t)
	_, page := f.team("GET", "/projects", nil)
	if !strings.Contains(tag(page, "/rotate"), "data-confirm=") {
		t.Error("the new secret form has no confirmation")
	}
	src := tag(page, "js/app.js")
	m := regexp.MustCompile(`src="([^"]+\?v=[0-9a-f]+)"`).FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("script is not versioned: %s", src)
	}
	if code, js := f.as(nil, "GET", m[1], nil); code != 200 || !strings.Contains(js, "data-confirm") {
		t.Errorf("script does not handle data-confirm: %d", code)
	}
}

func TestMembersAreNotOfferedProjectForms(t *testing.T) {
	f := setup(t)
	f.demoteToMember()
	if _, page := f.team("GET", "/projects", nil); strings.Contains(page, `action="/projects"`) {
		t.Error("a member is offered a form they can't submit")
	}
	if _, err := f.d.DB.Exec(`DELETE FROM projects`); err != nil {
		t.Fatal(err)
	}
	if _, page := f.team("GET", "/", nil); !strings.Contains(page, "Ask an owner to add a project") {
		t.Error("a member's empty board should say who can add a project")
	}
}

package controllers

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"desk/internal/apperr"
	"desk/internal/board"
	"desk/internal/server/middleware"
	"desk/internal/views"
)

func init() {
	Register(func(app fiber.Router, d Deps) {
		boardPage := func(c *fiber.Ctx, data views.BoardData) (err error) {
			data.Project, _ = uuid.Parse(c.Query("project"))
			if data.Selected == uuid.Nil {
				data.Selected = data.Project
			}
			if data.Projects, err = board.Projects(c.UserContext(), d.DB); err != nil {
				return err
			}
			// One query per column, so old finished items can't crowd out open ones.
			for _, s := range views.BoardColumns {
				f := board.Filter{Status: s, ProjectID: data.Project}
				if s == "done" {
					f.ChangedSince = d.Now().Add(-board.DoneShownFor)
				}
				items, err := board.List(c.UserContext(), d.DB, f)
				if err != nil {
					return err
				}
				data.Items = append(data.Items, items...)
			}
			return Render(c, views.Board(data))
		}
		app.Get("/", func(c *fiber.Ctx) error { return boardPage(c, views.BoardData{}) })

		for _, l := range []struct{ status, empty, active string }{
			{"inbox", "Nothing to triage.", "/inbox"},
			{"done", "Nothing finished yet.", ""},
			{"later", "Nothing parked.", ""},
			{"wontdo", "Nothing declined.", ""},
		} {
			app.Get("/"+l.status, func(c *fiber.Ctx) error {
				items, err := board.List(c.UserContext(), d.DB, board.Filter{Status: l.status})
				if err != nil {
					return err
				}
				return Render(c, views.ItemList(board.Label(l.status), l.active, l.empty, items))
			})
		}

		app.Post("/items", func(c *fiber.Ctx) error {
			project, err := uuid.Parse(c.FormValue("project_id"))
			if err != nil {
				return apperr.ErrNotFound
			}
			title, body := c.FormValue("title"), c.FormValue("body")
			if _, err := board.CreateTask(c.UserContext(), d.DB, project, title, body); err != nil {
				return fail(c, err, func(msg string) error {
					return boardPage(c, views.BoardData{Error: msg, Selected: project, Title: title, Body: body})
				})
			}
			return seeOther(c, "/")
		})

		itemPage := func(c *fiber.Ctx, id uuid.UUID, message, body string) (err error) {
			data := views.ItemData{Location: d.Zone(c), Error: message, Body: body}
			if data.Item, err = board.Get(c.UserContext(), d.DB, id); err != nil {
				return err
			}
			if data.History, err = board.History(c.UserContext(), d.DB, id, false); err != nil {
				return err
			}
			return Render(c, views.ItemPage(data))
		}

		app.Get("/items/:id", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			return itemPage(c, id, "", "")
		})

		me := func(c *fiber.Ctx) (string, error) {
			members, err := d.Auth.Members(c.UserContext(), middleware.OrgID(c))
			for _, m := range members {
				if m.UserID == middleware.UserID(c) {
					return m.Email, err
				}
			}
			return "", err
		}

		app.Post("/items/:id/status", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			by, err := me(c)
			if err != nil {
				return err
			}
			if err := board.SetStatus(c.UserContext(), d.DB, id, c.FormValue("status"), by); err != nil {
				return fail(c, err, func(msg string) error { return itemPage(c, id, msg, "") })
			}
			return seeOther(c, views.ItemPath(id))
		})

		app.Post("/items/:id/comments", func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			by, err := me(c)
			if err != nil {
				return err
			}
			public := c.FormValue("kind") == "reply"
			// A sender sees the author, so a reply doesn't carry a login email.
			if public {
				by = ""
			}
			body := c.FormValue("body")
			item, err := board.AddComment(c.UserContext(), d.DB, id, body, by, public)
			if err != nil {
				return fail(c, err, func(msg string) error { return itemPage(c, id, msg, body) })
			}
			if public {
				notifySender(c.UserContext(), d, item, body)
			}
			return seeOther(c, views.ItemPath(id))
		})

		projectsPage := func(c *fiber.Ctx, data views.ProjectsData) (err error) {
			data.BaseURL = d.BaseURL
			if data.Projects, err = board.Projects(c.UserContext(), d.DB); err != nil {
				return err
			}
			role, err := d.Auth.RoleIn(c.UserContext(), middleware.UserID(c), middleware.OrgID(c))
			if err != nil {
				return err
			}
			if role != "owner" {
				for i := range data.Projects {
					data.Projects[i].Secret = ""
				}
			}
			return Render(c, views.Projects(data))
		}
		app.Get("/projects", func(c *fiber.Ctx) error { return projectsPage(c, views.ProjectsData{}) })
		app.Post("/projects/:id/rotate", middleware.RequireOwner(d), func(c *fiber.Ctx) error {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			if err := board.RotateSecret(c.UserContext(), d.DB, id); err != nil {
				return err
			}
			return seeOther(c, "/projects")
		})
		app.Post("/projects", middleware.RequireOwner(d), func(c *fiber.Ctx) error {
			var types []string
			for _, t := range board.Types {
				if c.FormValue("type_"+t) != "" {
					types = append(types, t)
				}
			}
			if _, err := board.CreateProject(c.UserContext(), d.DB, c.FormValue("name"), types); err != nil {
				return fail(c, err, func(msg string) error {
					return projectsPage(c, views.ProjectsData{Error: msg, Rejected: true, Name: c.FormValue("name"), Types: types})
				})
			}
			return seeOther(c, "/projects")
		})
	})
}

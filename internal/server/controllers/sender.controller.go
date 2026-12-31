package controllers

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"desk/internal/apperr"
	"desk/internal/board"
	"desk/internal/orgctx"
	"desk/internal/sender"
	"desk/internal/server/middleware"
	"desk/internal/views"
)

const (
	senderCookie   = "desk_sender"
	senderLifetime = 12 * time.Hour
)

// These routes are outside the session middleware. Each one proves who is
// sending with a token sealed by the project's secret before touching anything.
func init() {
	Register(func(app fiber.Router, d Deps) {
		limit := middleware.RateLimit(30, 5*time.Minute, d.Now)
		reads := middleware.RateLimit(120, 5*time.Minute, d.Now)
		var used sender.Once

		project := func(c *fiber.Ctx) (board.Project, error) {
			id, err := ParamID(c, "project")
			if err != nil {
				return board.Project{}, err
			}
			p, err := board.ProjectForSender(c.UserContext(), d.DB, id)
			if err != nil {
				return p, err
			}
			c.SetUserContext(orgctx.With(c.UserContext(), p.OrgID))
			return p, nil
		}
		denied := func() error {
			return fiber.NewError(fiber.StatusUnauthorized, "This link has expired. Open Feedback in the app again.")
		}
		signedIn := func(c *fiber.Ctx) (views.SenderData, sender.Identity, error) {
			data := views.SenderData{Location: d.Zone(c)}
			p, err := project(c)
			if err != nil {
				return data, sender.Identity{}, err
			}
			id, err := sender.Open(p.Secret, sender.PurposeSession, c.Cookies(senderCookie), d.Now())
			if err != nil {
				return data, id, denied()
			}
			data.Project, data.Email = p, id.Email
			return data, id, nil
		}

		// The app's button lands here. The short-lived token is swapped for a
		// cookie and the redirect drops it from the address bar.
		app.Get("/f/:project/enter", limit, func(c *fiber.Ctx) error {
			p, err := project(c)
			if err != nil {
				return err
			}
			id, err := sender.Open(p.Secret, sender.PurposeEnter, c.Query("t"), d.Now())
			if err != nil || !used.Use(c.Query("t"), id.Expires, d.Now()) {
				return denied()
			}
			id.Expires = d.Now().Add(senderLifetime)
			value, err := sender.Seal(p.Secret, sender.PurposeSession, id)
			if err != nil {
				return err
			}
			c.Cookie(&fiber.Cookie{
				Name: senderCookie, Value: value, Path: "/f/" + p.ID.String(),
				HTTPOnly: true, Secure: d.SecureCookies, SameSite: fiber.CookieSameSiteLaxMode,
				MaxAge: int(senderLifetime.Seconds()),
			})
			return seeOther(c, "/f/"+p.ID.String())
		})

		home := func(c *fiber.Ctx, data views.SenderData) (err error) {
			data.Items, err = board.List(c.UserContext(), d.DB, board.Filter{ProjectID: data.Project.ID, ReporterEmail: data.Email})
			if err != nil {
				return err
			}
			return Render(c, views.SenderHome(data))
		}
		app.Get("/f/:project", reads, func(c *fiber.Ctx) error {
			data, _, err := signedIn(c)
			if err != nil {
				return err
			}
			data.Sent = c.Query("sent") != ""
			return home(c, data)
		})
		app.Post("/f/:project", limit, func(c *fiber.Ctx) error {
			data, id, err := signedIn(c)
			if err != nil {
				return err
			}
			item, err := board.Submit(c.UserContext(), d.DB, data.Project, c.FormValue("type"), c.FormValue("body"), id.Page, id.Email, id.Name, d.Now())
			if err != nil {
				return fail(c, err, func(msg string) error {
					data.Error = msg
					data.Type, data.Body = c.FormValue("type"), c.FormValue("body")
					return home(c, data)
				})
			}
			notifyOwners(c.UserContext(), d, item, "new "+item.Type, item.Body+"\n\nFrom "+id.Email)
			return seeOther(c, "/f/"+data.Project.ID.String()+"?sent=1")
		})

		itemPage := func(c *fiber.Ctx, data views.SenderData) (err error) {
			id, err := ParamID(c, "id")
			if err != nil {
				return err
			}
			if data.Item, err = board.GetForSender(c.UserContext(), d.DB, data.Project.ID, id, data.Email); err != nil {
				return err
			}
			if data.History, err = board.History(c.UserContext(), d.DB, id, true); err != nil {
				return err
			}
			return Render(c, views.SenderItem(data))
		}
		app.Get("/f/:project/items/:id", reads, func(c *fiber.Ctx) error {
			data, _, err := signedIn(c)
			if err != nil {
				return err
			}
			return itemPage(c, data)
		})
		app.Post("/f/:project/items/:id/reply", limit, func(c *fiber.Ctx) error {
			data, who, err := signedIn(c)
			if err != nil {
				return err
			}
			id, err := ParamID(c, "id")
			if err != nil {
				return apperr.ErrNotFound
			}
			item, err := board.SenderReply(c.UserContext(), d.DB, data.Project.ID, id, who.Email, who.Name, c.FormValue("body"), d.Now())
			if err != nil {
				return fail(c, err, func(msg string) error {
					data.Error = msg
					data.Body = c.FormValue("body")
					return itemPage(c, data)
				})
			}
			notifyOwners(c.UserContext(), d, item, "reply", c.FormValue("body")+"\n\nFrom "+who.Email)
			return seeOther(c, "/f/"+data.Project.ID.String()+"/items/"+id.String())
		})
	})
}

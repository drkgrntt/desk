package controllers

import (
	"github.com/gofiber/fiber/v2"

	"desk/internal/apperr"
)

// fail re-renders a form for the user's mistakes and passes other errors on.
func fail(c *fiber.Ctx, err error, render func(message string) error) error {
	msg, ok := apperr.Message(err)
	if !ok {
		return err
	}
	c.Status(fiber.StatusUnprocessableEntity)
	return render(msg)
}

func seeOther(c *fiber.Ctx, path string) error { return c.Redirect(path, fiber.StatusSeeOther) }

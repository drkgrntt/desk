package controllers

import (
	"context"
	"log/slog"
	"time"

	"desk/internal/auth"
	"desk/internal/board"
	"desk/internal/mail"
	"desk/internal/orgctx"
)

// send delivers in the background, after the work is saved, so a mail failure
// never loses an item. Nothing here reads the request after it returns. The
// demo org is used by strangers, so nothing from it is emailed.
func send(ctx context.Context, d Deps, to []string, subject, text string) {
	if org, _ := orgctx.From(ctx); d.Mail == nil || org == auth.DemoOrgID {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, addr := range to {
			if err := d.Mail.Send(ctx, mail.Message{To: addr, Subject: subject, Text: text}); err != nil {
				slog.Error("send email", "error", err)
			}
		}
	}()
}

// notifyOwners tells the org about something a sender did.
func notifyOwners(ctx context.Context, d Deps, i board.Item, what, body string) {
	to, err := board.OwnerEmails(ctx, d.DB)
	if err != nil {
		slog.Error("find owners to email", "error", err)
		return
	}
	send(ctx, d, to, "desk: "+what+" on "+i.Project, i.Title+"\n\n"+body+"\n\n"+d.BaseURL+"/items/"+i.ID.String())
}

// notifySender tells them there is a reply. The link into desk needs their app's
// button, so the reply itself is in the email.
func notifySender(ctx context.Context, d Deps, i board.Item, body string) {
	if i.ReporterEmail == "" {
		return
	}
	send(ctx, d, []string{i.ReporterEmail}, "A reply about your "+i.Project+" feedback",
		body+"\n\nYour message: "+i.Title+"\n\nTo answer, open Feedback in "+i.Project+".")
}

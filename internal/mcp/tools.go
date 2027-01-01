package mcp

import (
	"context"

	"github.com/drkgrntt/appkit/usage"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"desk/internal/apperr"
	"desk/internal/board"
)

type none struct{}

type listInput struct {
	Status    string `json:"status,omitempty" jsonschema:"inbox, todo, doing, done, later or wontdo"`
	ProjectID string `json:"project_id,omitempty"`
}

type itemInput struct {
	ID string `json:"id"`
}

type taskInput struct {
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
	Body      string `json:"body,omitempty"`
}

type statusInput struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type commentInput struct {
	ID   string `json:"id"`
	Body string `json:"body"`
}

func parseID(label, s string) (uuid.UUID, error) {
	v, err := uuid.Parse(s)
	if err != nil {
		return v, apperr.Invalid(label + " is not a valid id.")
	}
	return v, nil
}

type usageInput struct {
	Days  int  `json:"days,omitempty"`
	ByDay bool `json:"by_day,omitempty"`
}

func (t tools) addReadTools(s *sdk.Server) {
	add(s, "usage_report", "How often each signed-in page (by route pattern) and tool was used over the last days (default 30, at most 365; by_day splits them by UTC day). Owners only: your org's, by member.", true,
		func(ctx context.Context, in usageInput) (any, error) { return usage.Read(ctx, in.Days, in.ByDay) })
	add(s, "list_projects", "Projects that have a board.", true, func(ctx context.Context, _ none) (any, error) {
		p, err := board.Projects(ctx, t.DB)
		return map[string]any{"items": p}, err
	})
	add(s, "list_items", "Up to 100 items, most recently changed first.", true, func(ctx context.Context, in listInput) (any, error) {
		f := board.Filter{Status: in.Status}
		if in.ProjectID != "" {
			id, err := parseID("project_id", in.ProjectID)
			if err != nil {
				return nil, err
			}
			f.ProjectID = id
		}
		items, err := board.List(ctx, t.DB, f)
		return map[string]any{"items": items}, err
	})
	add(s, "get_item", "One item with its notes, replies and status history.", true, func(ctx context.Context, in itemInput) (any, error) {
		id, err := parseID("id", in.ID)
		if err != nil {
			return nil, err
		}
		item, err := board.Get(ctx, t.DB, id)
		if err != nil {
			return nil, err
		}
		history, err := board.History(ctx, t.DB, id, false)
		return map[string]any{"item": item, "history": history}, err
	})
}

func (t tools) addWriteTools(s *sdk.Server) {
	add(s, "create_task", "Add a to-do to a project's board.", false, func(ctx context.Context, in taskInput) (any, error) {
		project, err := parseID("project_id", in.ProjectID)
		if err != nil {
			return nil, err
		}
		id, err := board.CreateTask(ctx, t.DB, project, in.Title, in.Body)
		return map[string]any{"id": id}, err
	})
	add(s, "set_status", "Move an item.", false, func(ctx context.Context, in statusInput) (any, error) {
		id, err := parseID("id", in.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, board.SetStatus(ctx, t.DB, id, in.Status, "Claude")
	})
	// Notes only. Feedback text comes from outsiders, so nothing here may send it
	// (or anything else) back out; replies are written on the web page.
	add(s, "add_note", "Add a private note. The sender never sees it.", false, func(ctx context.Context, in commentInput) (any, error) {
		id, err := parseID("id", in.ID)
		if err != nil {
			return nil, err
		}
		_, err = board.AddComment(ctx, t.DB, id, in.Body, "Claude", false)
		return map[string]any{"ok": err == nil}, err
	})
}

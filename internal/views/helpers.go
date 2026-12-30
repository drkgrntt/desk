package views

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"desk/internal/board"
)

func path(kind string, id uuid.UUID) string { return "/" + kind + "/" + id.String() }

func title(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func when(t time.Time, loc *time.Location) string { return t.In(loc).Format("Jan 2, 3:04 PM") }

// BoardColumns are the only statuses with a column.
var BoardColumns = []string{"todo", "doing", "done"}

// BoardData is the three-column board.
type BoardData struct {
	Items    []board.Item
	Projects []board.Project
	Project  uuid.UUID
	Error    string
}

func column(items []board.Item, status string) (out []board.Item) {
	for _, i := range items {
		if i.Status == status {
			out = append(out, i)
		}
	}
	return out
}

// ItemData is one item as the team sees it.
type ItemData struct {
	Item     board.Item
	History  []board.Comment
	Location *time.Location
	Error    string
}

// ProjectsData is the projects page. Secrets show only to owners.
type ProjectsData struct {
	Projects []board.Project
	BaseURL  string
	Error    string
}

// SenderData is every page a sender sees. It carries no notes and no tasks.
type SenderData struct {
	Project  board.Project
	Email    string
	Items    []board.Item
	Item     board.Item
	History  []board.Comment
	Location *time.Location
	Sent     bool
	Error    string
}

func senderBase(d SenderData) string { return "/f/" + d.Project.ID.String() }

func who(c board.Comment) string {
	if c.Author != "" {
		return c.Author
	}
	if c.FromSender {
		return "Sender"
	}
	return "Team"
}

// ItemPath is the team's page for an item.
func ItemPath(id uuid.UUID) string { return path("items", id) }

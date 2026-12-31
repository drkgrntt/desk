package views

import (
	"slices"
	"strconv"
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
	// What a rejected new task held, so it can be shown again.
	Selected    uuid.UUID
	Title, Body string
}

func column(items []board.Item, status string) (out []board.Item) {
	for _, i := range items {
		if i.Status == status {
			out = append(out, i)
		}
	}
	return out
}

func (d ProjectsData) checked(t string) bool {
	return !d.Rejected || slices.Contains(d.Types, t)
}

// laneClass dims an empty column and sets the finished one apart.
func laneClass(items []board.Item, status string) string {
	c := "lane"
	if len(column(items, status)) == 0 {
		c += " lane-empty"
	}
	if status == "done" {
		c += " lane-done"
	}
	return c
}

// laneCount is how many items a column holds, marked when the list was cut off.
func laneCount(items []board.Item, status string) string {
	n := len(column(items, status))
	if n >= board.ListLimit {
		return strconv.Itoa(n) + "+"
	}
	return strconv.Itoa(n)
}

// listed counts a list that stops at board.ListLimit, so a full one isn't read
// as the whole total.
func listed(n int, word string) string {
	if n >= board.ListLimit {
		return "latest " + plural(n, word)
	}
	return plural(n, word)
}

func plural(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return strconv.Itoa(n) + " " + word
}

// ItemData is one item as the team sees it.
type ItemData struct {
	Item     board.Item
	History  []board.Comment
	Location *time.Location
	Error    string
	Body     string // a rejected note or reply
}

// ProjectsData is the projects page. Secrets show only to owners.
type ProjectsData struct {
	Projects []board.Project
	BaseURL  string
	Error    string
	// What a rejected new project held. Rejected tells no types ticked apart
	// from a fresh form, which has them all ticked.
	Rejected bool
	Name     string
	Types    []string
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
	// What a rejected message held.
	Type, Body string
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

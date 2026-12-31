// Package board is projects, the items on their boards and each item's history.
// Every query is scoped to the org in the context.
package board

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"desk/internal/apperr"
	"desk/internal/orgctx"
)

// Statuses in the order they are offered.
var Statuses = []string{"inbox", "todo", "doing", "done", "later", "wontdo"}

// Types a project can offer to senders.
var Types = []string{"bug", "idea", "other"}

// Label is how the team sees a status.
func Label(status string) string {
	return map[string]string{"inbox": "Inbox", "todo": "To do", "doing": "Doing", "done": "Done", "later": "Later", "wontdo": "Won't do"}[status]
}

// SenderLabel is how a sender sees a status.
func SenderLabel(status string) string {
	return map[string]string{"inbox": "Received", "todo": "Planned", "doing": "In progress", "done": "Done", "later": "Noted for later", "wontdo": "Not planned"}[status]
}

// ListLimit is the most items List returns.
const ListLimit = 100

const (
	maxTitle   = 200
	maxBody    = 5000
	hourlyCap  = 20
	maxHistory = 200
	// Keeps one sender from pushing everyone else out of the inbox.
	openCap = 30
	// DoneShownFor is how long an untouched done item stays on the board.
	DoneShownFor = 30 * 24 * time.Hour
)

type Project struct {
	ID     uuid.UUID `json:"id"`
	OrgID  uuid.UUID `json:"-"`
	Name   string    `json:"name"`
	Types  []string  `json:"types"`
	Secret string    `json:"-"`
}

type Item struct {
	ID            uuid.UUID `json:"id"`
	ProjectID     uuid.UUID `json:"project_id"`
	Project       string    `json:"project"`
	Kind          string    `json:"kind"`
	Type          string    `json:"type"`
	Status        string    `json:"status"`
	Title         string    `json:"title"`
	Body          string    `json:"body"`
	PageURL       string    `json:"page_url"`
	ReporterEmail string    `json:"reporter_email"`
	ReporterName  string    `json:"reporter_name"`
	CreatedAt     time.Time `json:"created_at"`
}

type Comment struct {
	Kind       string    `json:"kind"`
	FromSender bool      `json:"from_sender"`
	Author     string    `json:"author"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// text trims and bounds one field.
func text(label, s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if required && s == "" {
		return "", apperr.Invalid(label + " is required.")
	}
	if len([]rune(s)) > max {
		return "", apperr.Invalid(label + " is too long.")
	}
	if strings.ContainsRune(s, 0) {
		return "", apperr.Invalid(label + " has an invalid character.")
	}
	return s, nil
}

// ---- projects

func CreateProject(ctx context.Context, db *sql.DB, name string, types []string) (p Project, err error) {
	if p.OrgID, err = orgctx.From(ctx); err != nil {
		return p, err
	}
	if p.Name, err = text("Name", name, 100, true); err != nil {
		return p, err
	}
	for _, t := range Types {
		if slices.Contains(types, t) {
			p.Types = append(p.Types, t)
		}
	}
	if len(p.Types) == 0 {
		return p, apperr.Invalid("Pick at least one feedback type.")
	}
	if p.Secret, err = newSecret(); err != nil {
		return p, err
	}
	err = db.QueryRowContext(ctx, `INSERT INTO projects (org_id, name, types, secret) VALUES ($1, $2, $3, $4) RETURNING id`,
		p.OrgID, p.Name, strings.Join(p.Types, ","), p.Secret).Scan(&p.ID)
	return p, err
}

func newSecret() (string, error) {
	raw := make([]byte, 32)
	_, err := rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw), err
}

// RotateSecret replaces a project's secret. Links and sender sessions made with
// the old one stop working at once.
func RotateSecret(ctx context.Context, db *sql.DB, id uuid.UUID) error {
	org, err := orgctx.From(ctx)
	if err != nil {
		return err
	}
	secret, err := newSecret()
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `UPDATE projects SET secret = $3 WHERE id = $2 AND org_id = $1`, org, id, secret)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, apperr.ErrNotFound)
	}
	return nil
}

func Projects(ctx context.Context, db *sql.DB) ([]Project, error) {
	org, err := orgctx.From(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, name, types, secret FROM projects WHERE org_id = $1 ORDER BY name LIMIT 100`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		p := Project{OrgID: org}
		var types string
		if err := rows.Scan(&p.ID, &p.Name, &types, &p.Secret); err != nil {
			return nil, err
		}
		p.Types = strings.Split(types, ",")
		out = append(out, p)
	}
	return out, rows.Err()
}

// ProjectForSender finds a project and its org from the id alone. It is the one
// lookup not scoped by org; the caller must then prove knowledge of the secret.
func ProjectForSender(ctx context.Context, db *sql.DB, id uuid.UUID) (Project, error) {
	p := Project{ID: id}
	var types string
	err := db.QueryRowContext(ctx, `SELECT org_id, name, types, secret FROM projects WHERE id = $1`, id).Scan(&p.OrgID, &p.Name, &types, &p.Secret)
	if errors.Is(err, sql.ErrNoRows) {
		return p, apperr.ErrNotFound
	}
	p.Types = strings.Split(types, ",")
	return p, err
}

// ---- items

type Filter struct {
	Status        string
	ProjectID     uuid.UUID // zero means all
	ReporterEmail string    // set for a sender's own list: feedback only
	ChangedSince  time.Time // zero means any age
}

const selectItem = `SELECT i.id, i.project_id, p.name, i.kind, i.type, i.status, i.title, i.body, i.page_url,
	i.reporter_email, i.reporter_name, i.created_at
	FROM items i JOIN projects p ON p.id = i.project_id AND p.org_id = i.org_id
	WHERE i.org_id = $1`

type scanner interface{ Scan(...any) error }

func scanItem(s scanner) (i Item, err error) {
	err = s.Scan(&i.ID, &i.ProjectID, &i.Project, &i.Kind, &i.Type, &i.Status, &i.Title, &i.Body, &i.PageURL,
		&i.ReporterEmail, &i.ReporterName, &i.CreatedAt)
	return i, err
}

// List returns up to 100 items, newest change first.
func List(ctx context.Context, db *sql.DB, f Filter) ([]Item, error) {
	org, err := orgctx.From(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, selectItem+`
		AND ($2 = '' OR i.status = $2)
		AND ($3::uuid IS NULL OR i.project_id = $3)
		AND ($4 = '' OR (i.reporter_email = $4 AND i.kind = 'feedback'))
		AND ($6::timestamptz IS NULL OR i.updated_at >= $6)
		ORDER BY i.updated_at DESC LIMIT $5`,
		org, f.Status, uuid.NullUUID{UUID: f.ProjectID, Valid: f.ProjectID != uuid.Nil}, f.ReporterEmail, ListLimit,
		sql.NullTime{Time: f.ChangedSince, Valid: !f.ChangedSince.IsZero()})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		i, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func Get(ctx context.Context, db *sql.DB, id uuid.UUID) (Item, error) {
	org, err := orgctx.From(ctx)
	if err != nil {
		return Item{}, err
	}
	i, err := scanItem(db.QueryRowContext(ctx, selectItem+` AND i.id = $2`, org, id))
	if errors.Is(err, sql.ErrNoRows) {
		return i, apperr.ErrNotFound
	}
	return i, err
}

// GetForSender is Get limited to the sender's own feedback in one project.
func GetForSender(ctx context.Context, db *sql.DB, project, id uuid.UUID, email string) (Item, error) {
	i, err := Get(ctx, db, id)
	if err == nil && (email == "" || i.Kind != "feedback" || i.ProjectID != project || i.ReporterEmail != email) {
		return Item{}, apperr.ErrNotFound
	}
	return i, err
}

func insert(ctx context.Context, db *sql.DB, i Item) (uuid.UUID, error) {
	org, err := orgctx.From(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	// Selecting from projects makes another org's project id a miss.
	err = db.QueryRowContext(ctx, `INSERT INTO items (org_id, project_id, kind, type, status, title, body, page_url, reporter_email, reporter_name)
		SELECT org_id, id, $3, $4, $5, $6, $7, $8, $9, $10 FROM projects WHERE id = $2 AND org_id = $1 RETURNING id`,
		org, i.ProjectID, i.Kind, i.Type, i.Status, i.Title, i.Body, i.PageURL, i.ReporterEmail, i.ReporterName).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return id, apperr.ErrNotFound
	}
	return id, err
}

// CreateTask adds the team's own to-do.
func CreateTask(ctx context.Context, db *sql.DB, project uuid.UUID, title, body string) (uuid.UUID, error) {
	title, err := text("Title", title, maxTitle, true)
	if err != nil {
		return uuid.Nil, err
	}
	if body, err = text("Details", body, maxBody, false); err != nil {
		return uuid.Nil, err
	}
	return insert(ctx, db, Item{ProjectID: project, Kind: "task", Status: "todo", Title: title, Body: body})
}

// sending makes sender writes take turns, so parallel requests can't all pass
// the caps. One lock in memory is enough for one instance, and unlike a
// database lock it can't starve the connection pool.
var sending sync.Mutex

// underCap limits how much one sender can write in an hour.
func underCap(ctx context.Context, db *sql.DB, project uuid.UUID, email string, now time.Time) error {
	org, err := orgctx.From(ctx)
	if err != nil {
		return err
	}
	var n int
	err = db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM items WHERE org_id = $1 AND project_id = $2 AND reporter_email = $3 AND created_at > $4) +
		(SELECT count(*) FROM comments c JOIN items i ON i.id = c.item_id AND i.org_id = c.org_id
			WHERE c.org_id = $1 AND i.project_id = $2 AND i.reporter_email = $3 AND c.from_sender AND c.created_at > $4)`,
		org, project, email, now.Add(-time.Hour)).Scan(&n)
	if err == nil && n >= hourlyCap {
		err = apperr.Invalid("That's a lot of messages. Try again in an hour.")
	}
	return err
}

// Submit records a sender's feedback in the inbox.
func Submit(ctx context.Context, db *sql.DB, p Project, kind, body, page, email, name string, now time.Time) (Item, error) {
	if !slices.Contains(p.Types, kind) {
		return Item{}, apperr.Invalid("Pick a type from the list.")
	}
	body, err := text("Message", body, maxBody, true)
	if err != nil {
		return Item{}, err
	}
	sending.Lock()
	defer sending.Unlock()
	if err := underCap(ctx, db, p.ID, email, now); err != nil {
		return Item{}, err
	}
	var open int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE org_id = $1 AND project_id = $2 AND reporter_email = $3 AND status = 'inbox'`,
		p.OrgID, p.ID, email).Scan(&open); err != nil {
		return Item{}, err
	}
	if open >= openCap {
		return Item{}, apperr.Invalid("You have a lot waiting for an answer. Try again once we've read some.")
	}
	title, _, _ := strings.Cut(body, "\n")
	if r := []rune(title); len(r) > 80 {
		title = string(r[:80]) + "…"
	}
	if len(page) > 500 {
		page = ""
	}
	id, err := insert(ctx, db, Item{ProjectID: p.ID, Kind: "feedback", Type: kind, Status: "inbox",
		Title: title, Body: body, PageURL: page, ReporterEmail: email, ReporterName: name})
	if err != nil {
		return Item{}, err
	}
	return Get(ctx, db, id)
}

// SetStatus moves an item and records the move.
func SetStatus(ctx context.Context, db *sql.DB, id uuid.UUID, status, by string) error {
	org, err := orgctx.From(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(Statuses, status) {
		return apperr.Invalid("Unknown status.")
	}
	i, err := Get(ctx, db, id)
	if err != nil || i.Status == status {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE items SET status = $3, updated_at = now() WHERE id = $1 AND org_id = $2`, id, org, status); err != nil {
		return err
	}
	return addComment(ctx, db, id, Comment{Kind: "status", Author: by, Body: Label(i.Status) + " to " + Label(status)})
}

func addComment(ctx context.Context, db *sql.DB, item uuid.UUID, c Comment) error {
	org, err := orgctx.From(ctx)
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO comments (org_id, item_id, kind, from_sender, author_name, body)
		SELECT org_id, id, $3, $4, $5, $6 FROM items WHERE id = $2 AND org_id = $1`,
		org, item, c.Kind, c.FromSender, c.Author, c.Body)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, apperr.ErrNotFound)
	}
	_, err = db.ExecContext(ctx, `UPDATE items SET updated_at = now() WHERE id = $1 AND org_id = $2`, item, org)
	return err
}

// Comment adds an internal note, or a public reply when public is true.
func AddComment(ctx context.Context, db *sql.DB, item uuid.UUID, body, by string, public bool) (Item, error) {
	body, err := text("Message", body, maxBody, true)
	if err != nil {
		return Item{}, err
	}
	i, err := Get(ctx, db, item)
	if err != nil {
		return i, err
	}
	kind := "note"
	if public {
		if i.Kind != "feedback" {
			return i, apperr.Invalid("Only feedback can be replied to.")
		}
		kind = "reply"
	}
	return i, addComment(ctx, db, item, Comment{Kind: kind, Author: by, Body: body})
}

// SenderReply adds the sender's answer to their own item.
func SenderReply(ctx context.Context, db *sql.DB, project, item uuid.UUID, email, name, body string, now time.Time) (Item, error) {
	i, err := GetForSender(ctx, db, project, item, email)
	if err != nil {
		return i, err
	}
	if body, err = text("Message", body, maxBody, true); err != nil {
		return i, err
	}
	sending.Lock()
	defer sending.Unlock()
	if err := underCap(ctx, db, project, email, now); err != nil {
		return i, err
	}
	return i, addComment(ctx, db, item, Comment{Kind: "reply", FromSender: true, Author: name, Body: body})
}

// History is an item's comments, oldest first. publicOnly is what a sender sees.
func History(ctx context.Context, db *sql.DB, item uuid.UUID, publicOnly bool) ([]Comment, error) {
	org, err := orgctx.From(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT kind, from_sender, author_name, body, created_at FROM comments
		WHERE org_id = $1 AND item_id = $2 AND (NOT $3 OR kind = 'reply') ORDER BY created_at DESC LIMIT $4`,
		org, item, publicOnly, maxHistory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Comment
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.Kind, &c.FromSender, &c.Author, &c.Body, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	// The newest are kept when there are too many; show them oldest first.
	slices.Reverse(out)
	return out, rows.Err()
}

// OwnerEmails are who hears about new feedback in this org.
func OwnerEmails(ctx context.Context, db *sql.DB) ([]string, error) {
	org, err := orgctx.From(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT u.email FROM memberships m JOIN users u ON u.id = m.user_id WHERE m.org_id = $1 AND m.role = 'owner' LIMIT 10`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

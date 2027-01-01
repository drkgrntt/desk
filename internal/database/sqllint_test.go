package database_test

import (
	"testing"

	"github.com/drkgrntt/appkit/sqllint"
)

// Rule 2 of the tenancy rules: every SQL statement that touches an owned table
// filters or inserts org_id. The scan itself is appkit's sqllint; this file says
// what this app owns.

// A sender arrives with only a project id and a token sealed with that
// project's secret. This one statement finds the org from the id; nothing else
// may look up a project without its org.
const senderLookup = `SELECT org_id, name, types, secret FROM projects WHERE id = $1`

var rules = sqllint.Rules{
	Tables: []string{"projects", "items", "comments", "api_tokens", "sessions", "invites", "oauth_grants", "oauth_tokens", "usage_counts"},
	Exempt: []string{senderLookup},
}

func dynamicProblem(sql string) string { return rules.DynamicProblem("", sql) }

func sqlProblem(sql string) string { return rules.Problem(sql) }

func TestEverySQLStatementFiltersByOrg(t *testing.T) {
	rules.Scan(t, 14, "../../internal", "../../cmd")
}

// The lint must be able to fail, or it protects nothing.
func TestSQLLintCanFail(t *testing.T) {
	bad := map[string]string{
		"unfiltered read":      `SELECT id FROM projects WHERE id = $1`,
		"unfiltered update":    `UPDATE items SET stage = $2 WHERE id = $1`,
		"unfiltered delete":    `DELETE FROM comments WHERE id = $1`,
		"insert without org":   `INSERT INTO items (name, email) VALUES ($1, $2)`,
		"join missing a side":  `SELECT l.id FROM items l JOIN projects c ON c.id = l.project_id WHERE l.org_id = $1`,
		"one of three subsels": `t.lead_id IN (SELECT id FROM items WHERE org_id = $2) OR t.item_id IN (SELECT id FROM items WHERE project_id = $1)`,
		"org only selected":    `SELECT org_id, id FROM projects WHERE id = $1`,
	}
	for name, q := range bad {
		if sqlProblem(q) == "" {
			t.Errorf("%s was not flagged: %s", name, q)
		}
	}
	good := map[string]string{
		"filtered read":   `SELECT id FROM projects WHERE id = $1 AND org_id = $2`,
		"insert with org": `INSERT INTO items (org_id, name) VALUES ($1, $2)`,
		"join both sides": `SELECT l.id FROM items l JOIN projects c ON c.id = l.project_id AND c.org_id = l.org_id WHERE l.org_id = $1`,
		"by secret":       `SELECT user_id FROM sessions WHERE token_hash = $1`,
		"other table":     `SELECT id FROM users WHERE email = $1`,
	}
	for _, q := range []string{"DELETE FROM ", "UPDATE ", "SELECT id FROM "} {
		if dynamicProblem(q) == "" {
			t.Errorf("a run-time table name %q was not flagged", q)
		}
	}
	if dynamicProblem("FOR UPDATE") != "" || dynamicProblem("from") != "" {
		t.Error("ordinary text was flagged")
	}
	for name, q := range good {
		if why := sqlProblem(q); why != "" {
			t.Errorf("%s was flagged: %s (%s)", name, why, q)
		}
	}
}

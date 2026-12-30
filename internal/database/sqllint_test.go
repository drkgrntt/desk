package database_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Rule 2 of the tenancy rules: every SQL statement that touches an owned table
// filters or inserts org_id. This scans the SQL string literals in the Go code.
// It cannot see SQL built from pieces at run time, so a statement assembled
// that way needs its own cross-tenant test.

var (
	ownedRef = regexp.MustCompile(`(?is)\b(FROM|JOIN|UPDATE|INTO)\s+(projects|items|comments|api_tokens|sessions)\b`)
	// insertCols matches the column list of an INSERT, to check org_id is in it.
	insertCols = regexp.MustCompile(`(?is)\bINSERT\s+INTO\s+(projects|items|comments|api_tokens|sessions)\s*\(([^)]*)\)`)
	orgFilter  = regexp.MustCompile(`(?i)\borg_id\s*=`)
	// A row found by its secret hash decides the org, so it cannot be filtered
	// by an org it does not know yet.
	bySecret = regexp.MustCompile(`(?is)\bWHERE\b[^;]*\b(previous_)?token_hash\s*=\s*\$`)
)

// A sender arrives with only a project id and a token sealed with that
// project's secret. This one statement finds the org from the id; nothing else
// may look up a project without its org.
const senderLookup = `SELECT org_id, name, types, secret FROM projects WHERE id = $1`

// A literal that ends in a keyword has its table name added at run time, which
// the checks below cannot see, so none are allowed.
var dynamicTable = regexp.MustCompile(`(?is)(^\s*(SELECT|DELETE|INSERT)\b.*\b(FROM|JOIN|INTO)\s*$)|(^\s*UPDATE\s*$)`)

// dynamicProblem flags run-time table names.
func dynamicProblem(sql string) string {
	if dynamicTable.MatchString(sql) {
		return "builds a table name at run time; scope it by org and add a cross-tenant test"
	}
	return ""
}

// sqlProblem explains why one literal breaks the rule, or returns "".
func sqlProblem(sql string) string {
	refs := ownedRef.FindAllStringSubmatch(sql, -1)
	if len(refs) == 0 {
		return ""
	}
	var reads int
	for _, r := range refs {
		if !strings.EqualFold(r[1], "INTO") {
			reads++
		}
	}
	for _, m := range insertCols.FindAllStringSubmatch(sql, -1) {
		if !regexp.MustCompile(`(?i)\borg_id\b`).MatchString(m[2]) {
			return "INSERT into " + m[1] + " does not set org_id"
		}
	}
	if reads == 0 || bySecret.MatchString(sql) || sql == senderLookup {
		return ""
	}
	if got := len(orgFilter.FindAllString(sql, -1)); got < reads {
		return "reads or changes an owned table " + plural(reads) + " but filters org_id " + plural(got)
	}
	return ""
}

func plural(n int) string { return strconv.Itoa(n) + " time(s)" }

func TestEverySQLStatementFiltersByOrg(t *testing.T) {
	var checked int
	fset := token.NewFileSet()
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				sql, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				if why := dynamicProblem(sql); why != "" {
					t.Errorf("%s: %s:\n%s", fset.Position(lit.Pos()), why, strings.TrimSpace(sql))
				}
				if !ownedRef.MatchString(sql) {
					return true
				}
				checked++
				if why := sqlProblem(sql); why != "" {
					t.Errorf("%s: %s:\n%s", fset.Position(lit.Pos()), why, strings.TrimSpace(sql))
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// A scan that finds almost nothing is broken, not clean.
	if checked < 20 {
		t.Errorf("only %d SQL statements on owned tables were found", checked)
	}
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

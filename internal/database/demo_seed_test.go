package database_test

import (
	"os"
	"testing"

	"desk/internal/testutil"
)

// scripts/demo-seed.sql is run by hand on the live database, so it must only
// ever touch the demo account, and must keep up with new tables.
func TestDemoSeedResetsOnlyTheDemoAccount(t *testing.T) {
	const demo = "de300000-0000-4000-8000-000000000001"
	db := testutil.NewDB(t)
	script, err := os.ReadFile("../../scripts/demo-seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	number := func(query string, args ...any) (n int) {
		t.Helper()
		if err := db.QueryRow(query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Somebody else's data, which has to survive.
	exec(`INSERT INTO orgs (id, name) VALUES ('11111111-1111-4111-8111-111111111111', 'Real');
		INSERT INTO projects (org_id, name, secret) VALUES ('11111111-1111-4111-8111-111111111111', 'Real app', 's')`)
	checkNeighbor := func() {
		t.Helper()
		if n := number(`SELECT count(*) FROM projects WHERE org_id = '11111111-1111-4111-8111-111111111111'`); n != 1 {
			t.Errorf("the other org has %d rows in projects WHERE org_id = '11111111-1111-4111-8111-111111111111', want 1", n)
		}
	}

	// Every table holding this kind of data, apart from the ones left empty. The
	// demo org cannot invite or connect apps, and its usage is not counted.
	rows, err := db.Query(`SELECT table_name FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name = 'org_id' AND table_name NOT IN ('memberships', 'sessions', 'api_tokens', 'invites', 'oauth_grants', 'oauth_tokens', 'usage_counts')`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil || len(tables) == 0 {
		t.Fatalf("tables: %v %v", tables, err)
	}
	counts := func() map[string]int {
		m := map[string]int{}
		for _, table := range tables {
			m[table] = number(`SELECT count(*) FROM `+table+` WHERE org_id = $1`, demo)
		}
		return m
	}

	exec(string(script))
	first := counts()
	for table, n := range first {
		if n == 0 {
			t.Errorf("%s: the seed leaves it empty; add demo rows, or list it as skipped", table)
		}
	}

	// A token made during a demo goes with the next reset.
	exec(`INSERT INTO api_tokens (org_id, name, token_hash) VALUES ('de300000-0000-4000-8000-000000000001', 'made in a demo', 'x')`)
	exec(string(script))
	for table, n := range counts() {
		if n != first[table] {
			t.Errorf("%s: %d rows after a second run, %d after the first", table, n, first[table])
		}
	}
	if n := number(`SELECT count(*) FROM api_tokens WHERE org_id = $1`, demo); n != 0 {
		t.Errorf("%d demo tokens survived the reset", n)
	}

	// The login is shared, so a reset puts its role back.
	exec(`UPDATE memberships SET role = 'owner' WHERE org_id = 'de300000-0000-4000-8000-000000000001'`)
	exec(string(script))
	if n := number(`SELECT count(*) FROM memberships WHERE org_id = $1 AND role <> 'member'`, demo); n != 0 {
		t.Errorf("%d demo memberships kept a raised role through a reset", n)
	}

	// Project secrets come from gen_random_uuid(), not random(): both halves
	// are version 4 UUIDs without their dashes.
	if n := number(`SELECT count(*) FROM projects WHERE org_id = $1
		AND secret !~ '^[0-9a-f]{12}4[0-9a-f]{31}4[0-9a-f]{19}$'`, demo); n != 0 {
		t.Errorf("%d demo project secrets are not made from gen_random_uuid()", n)
	}
	checkNeighbor()
}

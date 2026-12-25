package history

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/screen"
)

// columnsOf is every column of db's tables, by "table.column", with its
// type, default and place in the key.
func columnsOf(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT m.name || '.' || c.name, c.type || '|' || c."notnull" || '|' || coalesce(c.dflt_value, '') || '|' || c.pk
		FROM sqlite_master m, pragma_table_info(m.name) c WHERE m.type = 'table'
		UNION SELECT name, 'index' FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, def string
		if err := rows.Scan(&name, &def); err != nil {
			t.Fatal(err)
		}
		out[name] = def
	}
	return out
}

// A database of each release opens with every table, column and index of a
// new one, and keeps its steps, also after 0.1.2 opened it in between.
func TestMigrate(t *testing.T) {
	ctx := context.Background()
	fresh, err := Open(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	want := columnsOf(t, fresh.db)
	read := func(file string) string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const opened = "; PRAGMA user_version = 1;"
	v012 := read("migrations/1.sql")
	for name, old := range map[string]string{
		"0.1.1":                     read("testdata/schema-0.1.1.sql") + opened,
		"0.1.2":                     v012 + opened,
		"0.1.2 cut off as it began": v012[:strings.Index(v012, "CREATE TABLE IF NOT EXISTS approvals")],
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			db, err := sql.Open("sqlite", filepath.Join(dir, "automan.db"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(old + `
				INSERT INTO steps (task_id, idx, text, started_at, target_w) VALUES ('t1', 0, 'Tapped “7”', 1, 30)`); err != nil {
				t.Fatal(err)
			}
			db.Close()
			for range 2 {
				s, err := Open(dir, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				got := columnsOf(t, s.db)
				for name, def := range want {
					if got[name] != def {
						t.Errorf("%s = %q, want %q", name, got[name], def)
					}
				}
				steps, err := s.Steps(ctx, "t1")
				if err != nil || len(steps) != 1 || steps[0].Target.W != 30 || steps[0].Screen != (screen.Size{}) {
					t.Errorf("steps = %+v, %v", steps, err)
				}
				if _, err := s.db.Exec(v012 + opened); err != nil {
					t.Fatal(err)
				}
				s.Close()
			}
		})
	}
}

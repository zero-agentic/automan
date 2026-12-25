package history

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
)

// migrationFiles are the migrations by number, from 1 without a gap. One
// that was released never changes: a change of the tables is a new file.
//
// 1 is the schema of 0.1.2. It creates only what is missing, as it also runs
// on the databases of 0.1.x, which kept no list of migrations.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// migrate runs the migrations db has not had, all in one transaction. The
// table migrations lists those it had: 0.1.x sets PRAGMA user_version to 1
// whenever it opens a database, a later one's too, so that says nothing. A
// database that had more than there are here is a later Automan's and stays
// as it is.
func migrate(db *sql.DB) error {
	files, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS migrations (version INTEGER PRIMARY KEY)"); err != nil {
		return err
	}
	var had int
	if err := tx.QueryRow("SELECT coalesce(max(version), 0) FROM migrations").Scan(&had); err != nil {
		return err
	}
	for v := had + 1; v <= len(files); v++ {
		stmts, err := migrationFiles.ReadFile(fmt.Sprintf("migrations/%d.sql", v))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(stmts)); err != nil {
			return fmt.Errorf("migration %d: %w", v, err)
		}
		if _, err := tx.Exec("INSERT INTO migrations (version) VALUES (?)", v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

package sqlite

import (
	"database/sql"
	"embed"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
	"github.com/pressly/goose/v3"
	"github.com/sn3d/tm/internal/client"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const migrationsDir = "migrations"

// runMigrations brings the database to the latest schema version.
// dbPath only gives the placeholder ticker for migration 00006; see placeholderTicker.
func runMigrations(db *sql.DB, dbPath string) error {
	goose.SetBaseFS(migrationsFS)
	if err := goose.SetDialect("sqlite3"); err != nil {
		return fmt.Errorf("goose dialect: %w", err)
	}
	// Errors still come back as return values.
	goose.SetLogger(goose.NopLogger())

	if err := stampLegacyDB(db); err != nil {
		return err
	}
	pending, err := needsProjectsMigration(db)
	if err != nil {
		return err
	}
	// Seed a placeholder project only if old tasks need an owner.
	// A new database must stay empty. Otherwise ~/.tm/local.db gets a
	// project named after ".tm" that collides with the first real import.
	seed := false
	if pending {
		if seed, err = hasExistingTasks(db); err != nil {
			return err
		}
		// 00006 always reads the scratch table, so create it even when it stays empty.
		if err := seedPlaceholderProject(db, dbPath, seed); err != nil {
			return err
		}
	}
	if err := goose.Up(db, migrationsDir); err != nil {
		return fmt.Errorf("goose up: %w", err)
	}
	if seed {
		if err := backfillCommentTimestamps(db); err != nil {
			return err
		}
	}
	return nil
}

// hasExistingTasks reports whether the database has any task rows.
func hasExistingTasks(db *sql.DB) (bool, error) {
	exists, err := tableExists(db, "tasks")
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&count); err != nil {
		return false, fmt.Errorf("count existing tasks: %w", err)
	}
	return count > 0, nil
}

// needsProjectsMigration reports whether migration 00006 still has to run.
// The placeholder seed and the comment backfill depend on it, so they run only once.
func needsProjectsMigration(db *sql.DB) (bool, error) {
	exists, err := tableExists(db, "projects")
	if err != nil {
		return false, err
	}
	return !exists, nil
}

// seedPlaceholderProject writes the placeholder ticker into a scratch table
// that migration 00006 reads. A table keeps the .sql file static.
// If populate is false, the table stays empty and 00006 creates no project.
func seedPlaceholderProject(db *sql.DB, dbPath string, populate bool) error {
	const create = `CREATE TABLE IF NOT EXISTS tm_migration_placeholder (
		ticker TEXT NOT NULL, display_name TEXT NOT NULL)`
	if _, err := db.Exec(create); err != nil {
		return fmt.Errorf("create migration placeholder table: %w", err)
	}
	if _, err := db.Exec(`DELETE FROM tm_migration_placeholder`); err != nil {
		return fmt.Errorf("reset migration placeholder: %w", err)
	}
	if !populate {
		return nil
	}
	ticker, display := placeholderTicker(dbPath)
	if _, err := db.Exec(
		`INSERT INTO tm_migration_placeholder (ticker, display_name) VALUES (?, ?)`,
		ticker, display); err != nil {
		return fmt.Errorf("seed migration placeholder: %w", err)
	}
	return nil
}

// placeholderTicker guesses the ticker for existing data from the database
// directory name, for example ~/.tm/projects/-Users-me-tm/tm.db gives "tm".
// The guess lets an upgrade work with no extra command.
// The user can change it later with `tm project rename`.
func placeholderTicker(dbPath string) (ticker, display string) {
	const fallback = "proj"
	if dbPath == "" || dbPath == ":memory:" {
		return fallback, fallback
	}
	dir := filepath.Base(filepath.Dir(dbPath))
	if derived, ok := client.DeriveTicker(dir); ok {
		return derived, derived
	}
	// Try the file name next.
	stem := strings.TrimSuffix(filepath.Base(dbPath), filepath.Ext(dbPath))
	if derived, ok := client.DeriveTicker(stem); ok {
		return derived, derived
	}
	return fallback, fallback
}

// backfillCommentTimestamps fills the empty created_at values that migration
// 00006 left. It runs in Go because SQL cannot easily decode the time in a ULID.
func backfillCommentTimestamps(db *sql.DB) error {
	rows, err := db.Query(`SELECT c.id, COALESCE(t.updated_at, '')
		FROM task_comments c
		LEFT JOIN tasks t ON t.project_id = c.project_id AND t.id = c.task_id
		WHERE c.created_at = ''`)
	if err != nil {
		return fmt.Errorf("scan comments needing timestamps: %w", err)
	}
	type pending struct{ id, taskUpdated string }
	var todo []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.taskUpdated); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan comment row: %w", err)
		}
		todo = append(todo, p)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate comment rows: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close comment rows: %w", err)
	}
	if len(todo) == 0 {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin comment backfill: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, p := range todo {
		ts := commentTimestamp(p.id, p.taskUpdated, now)
		if _, err := tx.Exec(`UPDATE task_comments SET created_at = ? WHERE id = ?`, ts, p.id); err != nil {
			return fmt.Errorf("backfill created_at for comment %q: %w", p.id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit comment backfill: %w", err)
	}
	return nil
}

// commentTimestamp uses the time in the ULID. If id is not a ULID, it uses
// the task's updated_at, then now.
func commentTimestamp(id, taskUpdated, now string) string {
	if parsed, err := ulid.ParseStrict(id); err == nil {
		return ulid.Time(parsed.Time()).UTC().Format(time.RFC3339Nano)
	}
	if taskUpdated != "" {
		return taskUpdated
	}
	return now
}

// stampLegacyDB handles a database made before goose: it has a tasks table
// but no goose_db_version table. It brings the schema up to 00001_init.sql
// and marks it as version 1, so goose.Up skips that migration.
// For any other database it does nothing.
func stampLegacyDB(db *sql.DB) error {
	if hasGoose, err := tableExists(db, "goose_db_version"); err != nil {
		return err
	} else if hasGoose {
		return nil
	}
	hasTasks, err := tableExists(db, "tasks")
	if err != nil {
		return err
	}
	if !hasTasks {
		return nil
	}
	if err := reconcileLegacyColumns(db); err != nil {
		return err
	}
	// Every CREATE in 00001_init.sql uses IF NOT EXISTS, so this only adds missing tables.
	if err := applyInitSchemaIdempotent(db); err != nil {
		return err
	}
	// The returned version is ignored, because the next statement sets it.
	if _, err := goose.EnsureDBVersion(db); err != nil {
		return fmt.Errorf("ensure goose version table: %w", err)
	}
	const stamp = `INSERT INTO goose_db_version (version_id, is_applied, tstamp)
		VALUES (?, 1, CURRENT_TIMESTAMP)`
	if _, err := db.Exec(stamp, 1); err != nil {
		return fmt.Errorf("stamp legacy db at version 1: %w", err)
	}
	return nil
}

// applyInitSchemaIdempotent runs the Up section of 00001_init.sql.
func applyInitSchemaIdempotent(db *sql.DB) error {
	raw, err := migrationsFS.ReadFile(migrationsDir + "/00001_init.sql")
	if err != nil {
		return fmt.Errorf("read init migration: %w", err)
	}
	sqlText := extractGooseUp(string(raw))
	if _, err := db.Exec(sqlText); err != nil {
		return fmt.Errorf("apply init schema to legacy db: %w", err)
	}
	return nil
}

// extractGooseUp returns the plain SQL between the `-- +goose Up` and
// `-- +goose Down` markers, without goose directives.
func extractGooseUp(text string) string {
	_, body, ok := strings.Cut(text, "-- +goose Up")
	if !ok {
		return ""
	}
	if down, _, found := strings.Cut(body, "-- +goose Down"); found {
		body = down
	}
	var out strings.Builder
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "-- +goose Statement") {
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String()
}

// reconcileLegacyColumns adds columns that the oldest databases do not have.
// SQLite has no ADD COLUMN IF NOT EXISTS, so "duplicate column" errors are ignored.
func reconcileLegacyColumns(db *sql.DB) error {
	stmts := []string{
		`ALTER TABLE tasks ADD COLUMN plan_id TEXT NOT NULL DEFAULT ''`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			msg := err.Error()
			// "no such table" is fine: the init schema creates the table later.
			if strings.Contains(msg, "duplicate column") || strings.Contains(msg, "no such table") {
				continue
			}
			return fmt.Errorf("reconcile legacy column: %w", err)
		}
	}
	return nil
}

func tableExists(db *sql.DB, name string) (bool, error) {
	const q = `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?`
	var one int
	err := db.QueryRow(q, name).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check table %q: %w", name, err)
	}
	return true, nil
}

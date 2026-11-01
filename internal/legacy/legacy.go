// Package legacy inspects the pre-registry per-directory storage under
// ~/.tm/projects/ that `tm migrate` imports from.
//
// It exists so two callers can share one answer: migrate, which reads the
// data, and the root command hook, which only needs to know whether a folder
// has legacy data still waiting to be imported. Keeping the detection here
// stops the notice and the migration from drifting apart — a folder the
// notice flags is exactly one migrate would act on.
package legacy

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sn3d/tm/internal/mdimport"
)

// Kind distinguishes the two legacy storage shapes.
type Kind int

const (
	KindSQLite Kind = iota
	KindFilestorage
)

func (k Kind) String() string {
	if k == KindFilestorage {
		return "markdown"
	}
	return "sqlite"
}

// Source is one legacy storage directory on disk.
type Source struct {
	Dir  string // absolute path of the legacy directory
	Kind Kind
	// TaskCount is how many tasks the source holds. Zero with a nil error
	// means a genuinely empty store (many are test leftovers).
	TaskCount int
	// Err is set when the store exists but could not be read. The source is
	// still returned so callers can report it rather than silently skip it.
	Err error
}

// Inspect identifies the legacy storage shape in dir, returning nil when dir
// is not a TM data directory at all.
func Inspect(dir string) *Source {
	dbPath := filepath.Join(dir, "tm.db")
	switch {
	case fileExists(dbPath):
		s := &Source{Dir: dir, Kind: KindSQLite}
		s.TaskCount, s.Err = countSQLiteTasks(dbPath)
		return s
	case mdimport.IsFilestorageDir(dir):
		s := &Source{Dir: dir, Kind: KindFilestorage}
		tasks, err := mdimport.ReadDir(dir)
		s.TaskCount, s.Err = len(tasks), err
		return s
	}
	return nil
}

// TaskIDs returns the bare task ids the source holds. It is how the notice
// tells "already migrated" from "has tasks the new database is missing"
// without importing anything.
//
// A source that cannot be read yields no ids and the read error.
func TaskIDs(s *Source) ([]string, error) {
	if s == nil {
		return nil, nil
	}
	if s.Kind == KindFilestorage {
		tasks, err := mdimport.ReadDir(s.Dir)
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(tasks))
		for _, t := range tasks {
			ids = append(ids, t.ID)
		}
		return ids, nil
	}
	return sqliteTaskIDs(filepath.Join(s.Dir, "tm.db"))
}

// countSQLiteTasks opens a legacy database read-only and counts its tasks,
// WITHOUT running migrations — the source must stay exactly as it is.
func countSQLiteTasks(dbPath string) (int, error) {
	db, err := openReadOnly(dbPath)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// sqliteTaskIDs reads the task ids out of a legacy database, read-only and
// unmigrated for the same reason as countSQLiteTasks.
func sqliteTaskIDs(dbPath string) ([]string, error) {
	db, err := openReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id FROM tasks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func openReadOnly(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		return nil, fmt.Errorf("open %s read-only: %w", dbPath, err)
	}
	return db, nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

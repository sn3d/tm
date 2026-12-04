// Package legacy finds old per-folder storage under ~/.tm/projects/.
// `tm migrate` and the "migration pending" notice both use it, so they
// always agree on which folders have old data.
package legacy

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sn3d/tm/internal/mdimport"
)

// Kind is the format of an old store.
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
	Dir       string // absolute path
	Kind      Kind
	TaskCount int
	// Err is set when the store exists but cannot be read.
	// Callers must report it, not skip it.
	Err error
}

// Inspect returns the old store in dir, or nil if dir has no TM data.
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

// TaskIDs returns the task IDs in the source, without a project.
// The notice uses them to find tasks that are not migrated yet.
// A nil source gives no IDs and no error.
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

// countSQLiteTasks opens the database read-only and does not migrate it,
// so the source stays unchanged.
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

// sqliteTaskIDs also reads without a migration, like countSQLiteTasks.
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

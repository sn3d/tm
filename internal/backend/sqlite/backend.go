package sqlite

import (
	"database/sql"
	"fmt"

	"github.com/sn3d/tm/internal/client"
	_ "modernc.org/sqlite"
)

type backend struct {
	db           *sql.DB
	projects     *projectsRepository
	tasks        *tasksRepository
	descriptions *descriptionsRepository
	comments     *commentsRepository
	events       *eventsRepository
	cursors      *actorCursorsRepository
}

// NewBackend opens or creates the SQLite database at dbPath and runs pending
// migrations. Use ":memory:" for a temporary store.
// One Backend holds every project in the database.
func NewBackend(dbPath string) (client.Backend, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", dbPath, err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	if err := runMigrations(db, dbPath); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &backend{
		db:           db,
		projects:     &projectsRepository{db: db},
		tasks:        &tasksRepository{db: db},
		descriptions: &descriptionsRepository{db: db},
		comments:     &commentsRepository{db: db},
		events:       &eventsRepository{db: db},
		cursors:      &actorCursorsRepository{db: db},
	}, nil
}

// NewBackendFromOptions is NewBackend with the path in opts["db_path"].
// It returns an error when db_path is empty.
func NewBackendFromOptions(opts map[string]string) (client.Backend, error) {
	dbPath := opts["db_path"]
	if dbPath == "" {
		return nil, fmt.Errorf("sqlite: no db_path configured; run 'tm init' to create an instance")
	}
	return NewBackend(dbPath)
}

// Close closes the database connection.
func (b *backend) Close() error {
	return b.db.Close()
}

func (b *backend) Projects() client.ProjectsRepository {
	return b.projects
}

func (b *backend) Tasks() client.TasksRepository {
	return b.tasks
}

func (b *backend) Descriptions() client.DescriptionsRepository {
	return b.descriptions
}

func (b *backend) Comments() client.CommentsRepository {
	return b.comments
}

func (b *backend) Events() client.EventsRepository {
	return b.events
}

func (b *backend) ActorCursors() client.ActorCursorRepository {
	return b.cursors
}

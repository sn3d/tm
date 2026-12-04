package client

import "time"

// Project is a group of tasks, identified by its ticker.
type Project struct {
	// Ticker is the canonical lowercase ID.
	Ticker string
	// DisplayName keeps the user's casing ("TM", "WebApp").
	DisplayName string
	// Name is the long name ("Task Manager for Agents").
	Name      string
	CreatedAt time.Time
	UpdatedAt time.Time
	// ArchivedAt hides the project from lists when not nil. Projects are
	// archived, not deleted, to keep their tasks and journal.
	ArchivedAt *time.Time
}

// Label returns DisplayName, or Ticker when DisplayName is empty.
func (p Project) Label() string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.Ticker
}

// ProjectsRepository stores projects. Every method canonicalises the ticker,
// so callers can pass user input.
type ProjectsRepository interface {
	// Save inserts or updates a project. It writes the canonical ticker back
	// into p, and uses it as DisplayName when DisplayName is empty. It keeps
	// CreatedAt from the first insert and sets UpdatedAt on every save.
	Save(p *Project) error
	// GetByTicker returns (nil, nil) when the project does not exist.
	GetByTicker(ticker string) (*Project, error)
	// GetAll returns projects sorted by ticker.
	GetAll(includeArchived bool) ([]Project, error)
	// TaskCounts returns the number of non-archived tasks for each ticker.
	TaskCounts() (map[string]int, error)
}

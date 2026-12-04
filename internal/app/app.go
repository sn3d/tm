package app

import (
	"fmt"

	"github.com/sn3d/tm/internal/backend/sqlite"
	"github.com/sn3d/tm/internal/client"
)

// NewClient returns a Client bound to the project in cfg.Resolved.
// Scope resolution must run first. If no project is resolved, NewClient
// returns an error, so no command writes to a guessed project.
func NewClient(cfg *client.Config) (*client.Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("no configuration loaded")
	}
	if cfg.Resolved.Project == "" {
		return nil, fmt.Errorf("no TM project selected; run 'tm init' here or in a parent directory, or pass --project TICKER")
	}
	b, err := newBackend(cfg)
	if err != nil {
		return nil, err
	}
	return client.New(b,
		client.WithActor(cfg.Actor),
		client.WithProject(cfg.Resolved.Project),
	), nil
}

// NewInstanceClient returns a Client for work across projects, such as
// `tm project` and `tm migrate`. If cfg.Resolved has no project,
// single-project operations on the Client return an error.
func NewInstanceClient(cfg *client.Config) (*client.Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("no configuration loaded")
	}
	b, err := newBackend(cfg)
	if err != nil {
		return nil, err
	}
	opts := []client.Option{client.WithActor(cfg.Actor)}
	// Also bind the current project, so one Client can serve both levels.
	if cfg.Resolved.Project != "" {
		opts = append(opts, client.WithProject(cfg.Resolved.Project))
	}
	return client.New(b, opts...), nil
}

func newBackend(cfg *client.Config) (client.Backend, error) {
	// Add new backends here.
	switch cfg.Backend {
	case "", "sqlite":
		return sqlite.NewBackend(resolveDBPath(cfg))
	default:
		return nil, fmt.Errorf("unknown backend %q (only %q is implemented)", cfg.Backend, "sqlite")
	}
}

// resolveDBPath falls back to the db_path option, which tests use.
func resolveDBPath(cfg *client.Config) string {
	if cfg.Resolved.DBPath != "" {
		return cfg.Resolved.DBPath
	}
	return cfg.Options["db_path"]
}

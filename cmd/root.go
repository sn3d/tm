package cmd

import (
	"context"
	"os"

	"github.com/sn3d/tm/cmd/board"
	"github.com/sn3d/tm/cmd/inbox"
	"github.com/sn3d/tm/cmd/journal"
	"github.com/sn3d/tm/cmd/project"
	"github.com/sn3d/tm/cmd/task"
	"github.com/sn3d/tm/cmd/timesheet"
	"github.com/sn3d/tm/internal/client"
	"github.com/sn3d/tm/internal/scope"
	"github.com/urfave/cli/v3"
)

// Root is the top-level tm command. Its Before hook puts the *client.Config
// on the context but opens no backend, so `tm --help` stays cheap.
//
// A failed scope resolution is not fatal here, because `tm init` and
// `tm project` must run in an unmapped folder. cfg.Resolved stays empty, and
// app.NewClient fails when a command needs a project.
var Root = &cli.Command{
	Name:  "tm",
	Usage: "Task Manager for (not only) Agents",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "project",
			Aliases: []string{"p"},
			Usage:   "Project ticker to act on (overrides the folder mapping and $TM_PROJECT).",
		},
		&cli.StringFlag{
			Name:  "instance",
			Usage: "DB instance to use (overrides the folder mapping and $TM_INSTANCE).",
		},
	},
	Before: func(ctx context.Context, command *cli.Command) (context.Context, error) {
		cfg, err := client.DefaultConfig()
		if err != nil {
			return ctx, err
		}
		// Precedence: --actor flag (applied later) > config > $USER > "cli".
		if cfg.Actor == "" {
			cfg.Actor = defaultCLIActor()
		}
		applyScope(cfg, command)
		// Unmigrated legacy data looks like data loss: the board shows an
		// empty project while an MCP server still writes to the old database.
		if cwd, err := os.Getwd(); err == nil {
			warnUnmigratedLegacyStderr(cfg, cwd, command.Args().First())
		}
		return context.WithValue(ctx, client.CfgKey, cfg), nil
	},
	Commands: []*cli.Command{
		initCmd,
		migrateCmd,
		project.Cmd,
		task.CreateCmd,
		task.ListCmd,
		task.GetCmd,
		task.EditCmd,
		task.CommentCmd,
		task.ArchiveCmd,
		task.UnarchiveCmd,
		board.Cmd,
		journal.Cmd,
		inbox.Cmd,
		timesheet.Cmd,
		mcpCmd,
	},
}

// applyScope sets cfg.Resolved from flags, then environment, then the
// longest-prefix folder mapping. On failure, cfg.Resolved stays zero.
func applyScope(cfg *client.Config, command *cli.Command) {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	override := scope.OverrideFromEnv(scope.Override{
		Project:  command.String("project"),
		Instance: command.String("instance"),
	})
	if resolved, err := scope.Resolve(cwd, cfg, override); err == nil {
		cfg.Resolved = resolved
	}
}

// ScopeOverride returns the project/instance override from the root flags,
// with the environment as fallback.
func ScopeOverride(command *cli.Command) scope.Override {
	return scope.OverrideFromEnv(scope.Override{
		Project:  command.String("project"),
		Instance: command.String("instance"),
	})
}

// defaultCLIActor returns $USER, or "cli" when it is empty (e.g. in CI).
func defaultCLIActor() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "cli"
}

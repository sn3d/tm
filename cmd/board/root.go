// Package board has the `tm board` command. It reads the flags, connects
// the client to the board model in internal/tui/board, and runs it.
package board

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	taskcmd "github.com/sn3d/tm/cmd/task"
	"github.com/sn3d/tm/internal/app"
	"github.com/sn3d/tm/internal/client"
	"github.com/sn3d/tm/internal/editor"
	"github.com/sn3d/tm/internal/tui"
	boardview "github.com/sn3d/tm/internal/tui/board"
	"github.com/urfave/cli/v3"
)

// Cmd is the `tm board` command.
var Cmd = &cli.Command{
	Name:  "board",
	Usage: "Show tasks as an interactive kanban board (Backlog / In Progress / Review / Done)",
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:  "mine",
			Usage: "Show only tasks assigned to the current actor.",
		},
		&cli.StringFlag{
			Name:  "parent",
			Usage: "Show only children of this parent task (e.g. a planning task).",
		},
		&cli.BoolFlag{
			Name:  "archived",
			Usage: "Show only archived tasks (default hides them).",
		},
		&cli.BoolFlag{
			Name:  "all",
			Usage: "Show every task including archived ones.",
		},
		app.ActorFlag,
	},
	Action: func(ctx context.Context, command *cli.Command) error {
		cfg := ctx.Value(client.CfgKey).(*client.Config)
		app.ApplyActor(cfg, command)
		c, err := app.NewClient(cfg)
		if err != nil {
			return err
		}

		if command.Bool("archived") && command.Bool("all") {
			return fmt.Errorf("--archived and --all are mutually exclusive")
		}
		archived := client.ArchivedActive
		switch {
		case command.Bool("archived"):
			archived = client.ArchivedOnly
		case command.Bool("all"):
			archived = client.ArchivedAll
		}

		// load applies --mine, --parent and --archived/--all on each reload.
		hasParent := command.IsSet("parent")
		parent, err := c.ParseRef(command.String("parent"))
		if err != nil {
			return err
		}
		mine := command.Bool("mine")
		actor := cfg.Actor

		load := func() ([]client.Task, error) {
			var (
				tasks []client.Task
				err   error
			)
			if hasParent {
				tasks, err = c.GetTasksByParent(parent, archived)
			} else {
				tasks, err = c.ListTasks(archived)
			}
			if err != nil {
				return nil, err
			}
			if mine {
				tasks = filterAssigned(tasks, actor)
			}
			return tasks, nil
		}

		// move changes only the state. It sends all other fields unchanged,
		// because EditTask replaces the full task.
		move := func(id client.TaskID, to client.TaskState) error {
			t, err := c.GetTask(id)
			if err != nil {
				return err
			}
			return c.EditTask(id, client.EditTaskInput{
				Subject:       t.Subject,
				Description:   t.Description,
				State:         to,
				AssignedAgent: t.AssignedAgent,
				DependsOn:     t.DependsOn,
				ParentID:      t.ParentID,
				Labels:        t.Labels,
				Mode:          t.Mode,
			})
		}

		// loadDetail also shows archived children: the user opens a parent
		// to see all of its children.
		loadDetail := func(id client.TaskID) (boardview.TaskDetail, error) {
			t, err := c.GetTask(id)
			if err != nil {
				return boardview.TaskDetail{}, err
			}
			comments, err := c.GetTaskComments(id)
			if err != nil {
				return boardview.TaskDetail{}, err
			}
			subtasks, err := c.GetTasksByParent(id, client.ArchivedAll)
			if err != nil {
				return boardview.TaskDetail{}, err
			}
			return boardview.TaskDetail{Task: *t, Comments: comments, Subtasks: subtasks}, nil
		}

		addComment := func(id client.TaskID, body string) error {
			return c.AddTaskComment(id, cfg.Actor, body)
		}

		// editTask uses the same template as `tm edit`, so the user can
		// change all fields. tea.ExecProcess stops the TUI while the editor
		// runs.
		editTask := func(id client.TaskID) tea.Cmd {
			t, err := c.GetTask(id)
			if err != nil {
				return func() tea.Msg { return boardview.ErrorMsg{Err: err} }
			}
			ed, finish, err := editor.TaskDraftCommand(taskcmd.DraftFromTask(t))
			if err != nil {
				return func() tea.Msg { return boardview.ErrorMsg{Err: err} }
			}
			return tea.ExecProcess(ed, func(execErr error) tea.Msg {
				draft, err := finish(execErr)
				if err != nil {
					return boardview.ErrorMsg{Err: err}
				}
				in, err := taskcmd.EditInputFromDraft(c, t, draft)
				if err != nil {
					return boardview.ErrorMsg{Err: err}
				}
				if err := c.EditTask(id, in); err != nil {
					return boardview.ErrorMsg{Err: err}
				}
				return boardview.TaskEditedMsg{}
			})
		}

		// archive also archives the descendants, as `tm archive` does.
		archive := func(id client.TaskID) (int, error) {
			return c.ArchiveTask(id, true)
		}

		resolver := tui.NewResolver(cfg.Styling)
		model := boardview.NewModel(resolver, load, move, loadDetail, addComment, editTask, archive)
		_, err = tea.NewProgram(model, tea.WithAltScreen()).Run()
		return err
	},
}

// filterAssigned keeps only the tasks assigned to actor. An empty actor
// keeps all tasks, so that the board is not empty without a reason.
func filterAssigned(in []client.Task, actor string) []client.Task {
	if actor == "" {
		return in
	}
	out := make([]client.Task, 0, len(in))
	for _, t := range in {
		if t.AssignedAgent == actor {
			out = append(out, t)
		}
	}
	return out
}

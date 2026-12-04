package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/fatih/color"
	"github.com/sn3d/tm/internal/app"
	"github.com/sn3d/tm/internal/client"
	"github.com/sn3d/tm/internal/legacy"
	"github.com/sn3d/tm/internal/scope"
)

// legacyNoticeSkip lists the commands that never print the notice. An agent
// on mcp cannot act on it, and migrate prints its own plan.
var legacyNoticeSkip = map[string]bool{
	"mcp":     true,
	"migrate": true,
	"help":    true,
	"h":       true,
}

// warnUnmigratedLegacy writes a hint to w when this folder's legacy data has
// tasks that the resolved project does not have.
//
// Any error skips the hint, because a hint must never break a command.
func warnUnmigratedLegacy(w io.Writer, cfg *client.Config, cwd, command string) {
	if legacyNoticeSkip[command] {
		return
	}
	// Without a project there is nothing to compare.
	if cfg == nil || cfg.Resolved.Project == "" {
		return
	}
	root, err := scope.LegacyProjectsDir()
	if err != nil {
		return
	}
	dirs, err := scope.LegacyDirsFor(cwd, root)
	if err != nil || len(dirs) == 0 {
		return
	}
	src := legacy.Inspect(dirs[0])
	if src == nil || src.Err != nil || src.TaskCount == 0 {
		return
	}

	ids, err := legacy.TaskIDs(src)
	if err != nil || len(ids) == 0 {
		return
	}
	c, err := app.NewClient(cfg)
	if err != nil {
		return
	}
	tasks, err := c.Backend().Tasks().GetAll(cfg.Resolved.Project)
	if err != nil {
		return
	}
	// Archived tasks count, because migrate does not re-import them.
	have := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		have[t.ID.ID] = true
	}
	missing := 0
	for _, id := range ids {
		if !have[id] {
			missing++
		}
	}
	if missing == 0 {
		return
	}

	fmt.Fprintf(w, "%s %d task(s) in this folder's legacy TM database are not in %s yet.\n",
		color.YellowString("!"), missing, cfg.Resolved.Project)
	fmt.Fprintln(w, color.HiBlackString("  Run 'tm migrate' here to import them."))
}

// warnUnmigratedLegacyStderr writes the hint to stderr, so it does not
// corrupt piped output and shows before `tm board` takes the screen.
func warnUnmigratedLegacyStderr(cfg *client.Config, cwd, command string) {
	warnUnmigratedLegacy(os.Stderr, cfg, cwd, command)
}

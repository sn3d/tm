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

// legacyNoticeSkip lists the commands that must never print the notice.
//
// mcp speaks JSON-RPC on stdout and is the very thing still writing to the
// old databases — a banner there would be noise an agent cannot act on, and
// migrate prints its own plan.
var legacyNoticeSkip = map[string]bool{
	"mcp":     true,
	"migrate": true,
	"help":    true,
	"h":       true,
}

// warnUnmigratedLegacy prints a one-line hint to stderr when this folder has
// legacy per-directory data holding tasks the resolved project does not.
//
// Everything here is best-effort: a failure to read the old store, a missing
// mapping, an unopenable target — any of them mean the notice is skipped, not
// that the command fails. A hint is never worth breaking a working command
// over.
//
// Output goes to stderr so it cannot corrupt a piped `tm list` or the MCP
// stdio stream, and so `tm board` can print it before bubbletea takes the
// screen.
func warnUnmigratedLegacy(w io.Writer, cfg *client.Config, cwd, command string) {
	if legacyNoticeSkip[command] {
		return
	}
	// Without a resolved project there is nothing to compare the legacy
	// store against; `tm init` handles that case.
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
	// Archived tasks count as migrated: migrate would not re-import one, so
	// the notice must not claim it is missing.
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

// warnUnmigratedLegacyStderr is the wiring the root hook calls: same check,
// writing to stderr.
func warnUnmigratedLegacyStderr(cfg *client.Config, cwd, command string) {
	warnUnmigratedLegacy(os.Stderr, cfg, cwd, command)
}

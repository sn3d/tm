package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fatih/color"
	"github.com/sn3d/tm/internal/app"
	"github.com/sn3d/tm/internal/backend/sqlite"
	"github.com/sn3d/tm/internal/client"
	"github.com/sn3d/tm/internal/legacy"
	"github.com/sn3d/tm/internal/mdimport"
	"github.com/sn3d/tm/internal/scope"
	"github.com/sn3d/tm/internal/tui"
	"github.com/urfave/cli/v3"
)

// migrateCmd folds a pre-registry per-directory database under
// ~/.tm/projects/ (or a filestorage markdown directory) into the target
// instance's single database. It always acts on the current folder only.
//
// Source databases are left untouched on disk. Nothing is deleted, and
// re-running is safe and incremental: import is keyed on (project, id), so a
// project already in the target keeps its ticker and gains only the tasks it
// is missing.
var migrateCmd = &cli.Command{
	Name:  "migrate",
	Usage: "Fold this folder's legacy per-directory database into the current instance",
	Description: `Looks under ~/.tm/projects/ for the per-directory sqlite database or
filestorage markdown directory TM used before projects were entities, and
imports it as a project in the target instance.

Only the current folder's legacy data is migrated — the directory whose
sanitised name matches the cwd, or the nearest ancestor that has one,
mirroring how every other command finds this repo's project. Migrating one
project at a time is deliberate: a sweep of every legacy directory at once
imports data for repos you are not looking at, under tickers derived from
lossy directory names.

The ticker is derived from the directory's trailing path segment,
canonicalised and truncated to 15 characters. Task IDs are preserved: the
composite (project_id, id) primary key makes collisions impossible.

Source data is never modified or deleted. Re-running is safe and
incremental: a project already present in the target keeps its ticker, and
only tasks whose IDs are missing there are imported — so a legacy database
that kept growing (because an MCP server still writes to it) can be topped
up by running migrate again.`,
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:  "dry-run",
			Usage: "Print the plan and exit without writing anything.",
		},
		&cli.BoolFlag{
			Name:  "yes",
			Usage: "Skip the confirmation prompt (required when not on a terminal).",
		},
		&cli.BoolFlag{
			Name:  "include-empty",
			Usage: "Import databases with no tasks too (skipped by default; many are test leftovers).",
		},
		&cli.StringFlag{
			Name:  "source",
			Usage: "Directory to scan instead of ~/.tm/projects (useful for testing).",
		},
	},
	Action: func(ctx context.Context, command *cli.Command) error {
		cfg := ctx.Value(client.CfgKey).(*client.Config)
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("resolve cwd: %w", err)
		}
		return runMigrate(cfg, command, cwd, os.Stdin)
	},
}

// plannedSource is one legacy directory and the project it will become.
type plannedSource struct {
	Dir       string // absolute path of the legacy directory
	Name      string // its base name, e.g. "-Users-zdenkovrabel-unravela-tm"
	Kind      legacy.Kind
	Ticker    string // derived, de-duplicated, canonical
	TaskCount int
	// RepoPath is the folder the sanitised name decodes back to, when that
	// directory actually exists. Only then is a mapping written — the
	// sanitisation is lossy, so an unverified guess must not become config.
	RepoPath string
	Skip     bool
	SkipWhy  string
}

func runMigrate(cfg *client.Config, command *cli.Command, cwd string, stdin *os.File) error {
	sourceDir := command.String("source")
	if sourceDir == "" {
		var err error
		if sourceDir, err = scope.LegacyProjectsDir(); err != nil {
			return err
		}
	}

	resolved, err := scope.ResolveInstanceOnly(cwd, cfg, ScopeOverride(command))
	if err != nil {
		return err
	}
	cfg.Resolved = resolved

	// The legacy layout keys a database on the sanitised absolute path, so
	// the cwd (or the nearest ancestor with legacy data) names exactly one
	// directory to import.
	dirs, err := scope.LegacyDirsFor(cwd, sourceDir)
	if err != nil {
		return err
	}
	if len(dirs) == 0 {
		fmt.Printf("No legacy TM data for %s under %s.\n", cwd, sourceDir)
		return nil
	}
	fmt.Printf("Migrating %s …\n\n", dirs[0])
	sources, err := scanDirs(dirs[:1], command.Bool("include-empty"))
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		fmt.Println(color.HiBlackString("Nothing to migrate."))
		return nil
	}

	importable := 0
	for _, s := range sources {
		if !s.Skip {
			importable++
		}
	}
	fmt.Printf("Found %d legacy source(s), %d to import.\n", len(sources), importable)
	fmt.Printf("Target instance: %s (%s)\n\n", resolved.Instance, resolved.DBPath)
	printPlan(sources)

	if command.Bool("dry-run") {
		fmt.Println()
		fmt.Println(color.HiBlackString("--dry-run: nothing was written."))
		return nil
	}
	if importable == 0 {
		fmt.Println()
		fmt.Println(color.HiBlackString("Nothing to import."))
		return nil
	}
	if !command.Bool("yes") {
		ok, err := confirm(stdin)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Println(color.HiBlackString("Aborted; nothing was written."))
			return nil
		}
	}

	return importAll(cfg, sources)
}

// scanDirs inspects the given legacy directories, keeping those that are a
// recognised TM storage shape and assigning each a ticker. It is the shared
// body of the whole-root sweep and the single-folder default.
func scanDirs(dirs []string, includeEmpty bool) ([]plannedSource, error) {
	// used tracks tickers already handed out so duplicates get a numeric
	// suffix rather than colliding on the primary key.
	used := map[string]bool{}
	out := make([]plannedSource, 0, len(dirs))
	for _, dir := range dirs {
		name := filepath.Base(dir)
		src := legacy.Inspect(dir)
		if src == nil {
			continue // not a TM data directory
		}
		s := plannedSource{Dir: dir, Name: name, Kind: src.Kind, TaskCount: src.TaskCount}
		if src.Err != nil {
			s.Skip, s.SkipWhy = true, "unreadable: "+src.Err.Error()
		}

		if !s.Skip && s.TaskCount == 0 && !includeEmpty {
			s.Skip, s.SkipWhy = true, "empty"
		}
		if !s.Skip {
			s.Ticker = uniqueTicker(name, used)
			used[s.Ticker] = true
		}
		// The sanitised name reverses to a path only approximately, so a
		// mapping is written only when the decoded directory really exists.
		if repo := scope.UnsanitizePath(name); repo != "" && dirExists(repo) {
			s.RepoPath = repo
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// uniqueTicker derives a ticker from a legacy directory name, de-duplicating
// with a numeric suffix. Truncation keeps room for the suffix so "proj1" can
// never overflow the 15-character limit.
func uniqueTicker(dirName string, used map[string]bool) string {
	base, ok := client.DeriveTicker(dirName)
	if !ok {
		base = "proj"
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		suffix := fmt.Sprintf("%d", i)
		trimmed := base
		if len(trimmed)+len(suffix) > client.TickerMaxLen {
			trimmed = trimmed[:client.TickerMaxLen-len(suffix)]
		}
		cand := trimmed + suffix
		if !used[cand] {
			return cand
		}
	}
}

func printPlan(sources []plannedSource) {
	bold := color.New(color.Bold).Sprint
	fmt.Println(tui.PadRight(bold("SOURCE"), 44) +
		tui.PadRight(bold("KIND"), 10) +
		tui.PadRight(bold("TICKER"), 18) + bold("TASKS"))
	for _, s := range sources {
		ticker := s.Ticker
		if s.Skip {
			ticker = color.YellowString("SKIP")
		}
		line := tui.PadRight(tui.Truncate(s.Name, 42), 44) +
			tui.PadRight(s.Kind.String(), 10) +
			tui.PadRight(ticker, 18) +
			fmt.Sprintf("%d", s.TaskCount)
		if s.Skip && s.SkipWhy != "" {
			line += color.HiBlackString("  (" + s.SkipWhy + ")")
		}
		fmt.Println(line)
	}
}

func confirm(stdin *os.File) (bool, error) {
	fmt.Print("\nProceed? [y/N] ")
	reader := bufio.NewReader(stdin)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		// A closed stdin (piped, no input) must not be read as consent.
		return false, fmt.Errorf("cannot read confirmation; pass --yes to proceed non-interactively")
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// importer carries the per-run state of a migrate: the target client and the
// dependency links deferred until every task exists.
//
// State lives on a struct rather than package vars so two runs in one process
// (the tests do exactly this) cannot leak deps into each other.
type importer struct {
	target *client.Client
	// pending holds dependency lists to write in a second pass. A task may
	// reference a sibling not yet imported, and task_deps has a foreign key
	// onto tasks, so the edges go in only after every node exists.
	pending []pendingDep
	// existing is the set of bare task ids already in the target project
	// currently being imported. A re-run must top up a partially migrated
	// project without overwriting tasks the user has since edited, so a task
	// whose id is in this set is left alone.
	existing map[string]bool
}

// pendingDep is one task's deferred dependency list.
type pendingDep struct {
	project string
	ref     client.TaskID
	deps    []client.TaskID
}

// importAll opens the target instance once and imports each planned source.
func importAll(cfg *client.Config, sources []plannedSource) error {
	target, err := app.NewInstanceClient(cfg)
	if err != nil {
		return err
	}
	imp := &importer{target: target}

	imported, uptodate := 0, 0
	for _, s := range sources {
		if s.Skip {
			continue
		}
		existing, err := target.Projects().GetByTicker(s.Ticker)
		if err != nil {
			return err
		}
		// A project already present means a previous run imported it. The
		// legacy database may have grown since (an MCP server still writing
		// to it), so the import continues — keyed on task id, it adds only
		// what is missing instead of double-writing or bailing out.
		if existing != nil {
			if err := imp.loadExisting(s.Ticker); err != nil {
				return err
			}
		} else {
			imp.existing = nil
		}

		n, err := imp.importSource(s)
		if err != nil {
			return fmt.Errorf("import %s: %w", s.Name, err)
		}
		switch {
		case existing == nil:
			fmt.Printf("%s %s -> %s (%d tasks)\n", color.GreenString("✓"), s.Name, s.Ticker, n)
			imported++
		case n > 0:
			fmt.Printf("%s %s -> %s (%d new task(s) added to the existing project)\n",
				color.GreenString("✓"), s.Name, existing.Label(), n)
			imported++
		default:
			fmt.Printf("%s %s -> %s already up to date\n",
				color.HiBlackString("•"), s.Name, existing.Label())
			uptodate++
		}

		if s.RepoPath != "" {
			if err := cfg.SetMapping(s.RepoPath, cfg.Resolved.Instance, s.Ticker); err != nil {
				return err
			}
		}
	}

	// Dependency edges go in last, once every task across every imported
	// project exists.
	if err := imp.flushPending(); err != nil {
		return fmt.Errorf("link dependencies: %w", err)
	}

	// The mapping is worth persisting even when no task was new: a project
	// imported by an earlier run may still be missing its folder mapping.
	if err := cfg.SaveCentral(); err != nil {
		return err
	}
	fmt.Printf("\n%s Imported %d project(s), %d already up to date.\n",
		color.GreenString("✓"), imported, uptodate)
	fmt.Println(color.HiBlackString("Source data was not modified."))
	return nil
}

// importSource dispatches on the legacy storage shape.
func (imp *importer) importSource(s plannedSource) (int, error) {
	// Only create the project row when it is absent — Save would otherwise
	// overwrite a display name the user has since set.
	if imp.existing == nil {
		project := &client.Project{Ticker: s.Ticker, DisplayName: s.Ticker}
		if err := imp.target.Projects().Save(project); err != nil {
			return 0, err
		}
	}
	switch s.Kind {
	case legacy.KindFilestorage:
		return imp.importMarkdown(s)
	default:
		return imp.importSQLite(s)
	}
}

// importSQLite copies tasks, descriptions and comments out of a legacy
// database. The source is opened through sqlite.NewBackend on a COPY of the
// file, so migration 00006 can run against the copy without touching the
// original — source databases are left untouched on disk.
func (imp *importer) importSQLite(s plannedSource) (int, error) {
	tmp, err := os.CreateTemp("", "tm-migrate-*.db")
	if err != nil {
		return 0, fmt.Errorf("create scratch copy: %w", err)
	}
	scratch := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(scratch)

	if err := copyFile(filepath.Join(s.Dir, "tm.db"), scratch); err != nil {
		return 0, err
	}
	srcBackend, err := sqlite.NewBackend(scratch)
	if err != nil {
		return 0, fmt.Errorf("open scratch copy: %w", err)
	}
	// The copy has been migrated to the current schema, so its data is
	// reachable through the normal repositories. Its placeholder project is
	// whatever 00006 derived; read the tasks out from under it.
	srcProjects, err := srcBackend.Projects().GetAll(true)
	if err != nil {
		return 0, err
	}

	count := 0
	for _, sp := range srcProjects {
		tasks, err := srcBackend.Tasks().GetAll(sp.Ticker)
		if err != nil {
			return 0, err
		}
		for i := range tasks {
			t := tasks[i]
			srcRef := t.ID
			// GetAll does not join the description; fetch it explicitly so
			// the body is not silently dropped on import.
			body, err := srcBackend.Descriptions().Get(srcRef)
			if err != nil {
				return 0, err
			}
			t.Description = body
			// IDs are preserved — the composite key makes collisions
			// impossible, which is what makes folding many databases
			// together tractable.
			t.ID = client.TaskRef{Project: s.Ticker, ID: srcRef.ID}
			t.ParentID = requalify(t.ParentID, s.Ticker)
			for j := range t.DependsOn {
				t.DependsOn[j] = requalify(t.DependsOn[j], s.Ticker)
			}
			if err := imp.saveTask(s.Ticker, &t); err != nil {
				if errors.Is(err, errTaskExists) {
					continue
				}
				return 0, err
			}
			comments, err := srcBackend.Comments().GetForTask(srcRef)
			if err != nil {
				return 0, err
			}
			for _, cm := range comments {
				c := cm
				if err := imp.target.Backend().Comments().Add(t.ID, &c); err != nil {
					return 0, fmt.Errorf("import comment %q: %w", cm.ID, err)
				}
			}
			count++
		}
	}
	return count, nil
}

// importMarkdown parses each .md file through the preserved filestorage
// parser. This import path is the one piece of filestorage that had to
// outlive the backend: deleting it before this worked would have orphaned
// any checked-in markdown tasks.
func (imp *importer) importMarkdown(s plannedSource) (int, error) {
	tasks, err := mdimport.ReadDir(s.Dir)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, mt := range tasks {
		ref := client.TaskRef{Project: s.Ticker, ID: mt.ID}
		t := client.Task{
			ID:            ref,
			Subject:       mt.Subject,
			Description:   mt.Description,
			State:         mt.State,
			AssignedAgent: mt.AssignedAgent,
			ParentID:      bareRef(s.Ticker, mt.ParentID),
			Labels:        mt.Labels,
			Mode:          mt.Mode,
			CreatedAt:     mt.CreatedAt,
			ArchivedAt:    mt.ArchivedAt,
		}
		for _, d := range mt.DependsOn {
			if r := bareRef(s.Ticker, d); !r.IsZero() {
				t.DependsOn = append(t.DependsOn, r)
			}
		}
		if err := imp.saveTask(s.Ticker, &t); err != nil {
			if errors.Is(err, errTaskExists) {
				continue
			}
			return 0, err
		}
		for _, mc := range mt.Comments {
			c := client.Comment{ID: mc.ID, Who: mc.Who, Comment: mc.Body}
			if err := imp.target.Backend().Comments().Add(ref, &c); err != nil {
				return 0, fmt.Errorf("import comment %q: %w", mc.ID, err)
			}
		}
		count++
	}
	return count, nil
}

// loadExisting records which task ids the target project already holds, so a
// re-run imports only what is missing. Archived tasks count as present —
// re-importing one would resurrect something deliberately put away.
func (imp *importer) loadExisting(ticker string) error {
	tasks, err := imp.target.Backend().Tasks().GetAll(ticker)
	if err != nil {
		return err
	}
	ids := make(map[string]bool, len(tasks))
	for _, t := range tasks {
		ids[t.ID.ID] = true
	}
	imp.existing = ids
	return nil
}

// saveTask writes a task with its dependency list deferred to flushPending.
// A task already present in the target is skipped: an incremental re-run
// adds what is new without overwriting local edits.
func (imp *importer) saveTask(project string, t *client.Task) error {
	if imp.existing[t.ID.ID] {
		return errTaskExists
	}
	deps := t.DependsOn
	t.DependsOn = nil
	if err := imp.target.Backend().Tasks().Save(project, t); err != nil {
		return err
	}
	if imp.existing != nil {
		// Keep the set current so a duplicate id inside one source cannot be
		// written twice.
		imp.existing[t.ID.ID] = true
	}
	if len(deps) > 0 {
		imp.pending = append(imp.pending, pendingDep{project: project, ref: t.ID, deps: deps})
	}
	return nil
}

// errTaskExists reports that a task was already in the target and was left
// alone. It is a signal, not a failure: the caller moves on to the next task
// without counting it as imported.
var errTaskExists = errors.New("task already present")

// flushPending re-saves each task with its dependency list now that every
// referenced task exists. A dep whose target did not survive the import is
// dropped rather than failing the whole migration on one dangling reference —
// the alternative is losing every other task to one bad edge.
func (imp *importer) flushPending() error {
	for _, p := range imp.pending {
		t, err := imp.target.Backend().Tasks().GetByID(p.ref)
		if err != nil {
			return err
		}
		if t == nil {
			continue
		}
		kept := make([]client.TaskID, 0, len(p.deps))
		for _, d := range p.deps {
			dt, err := imp.target.Backend().Tasks().GetByID(d)
			if err != nil {
				return err
			}
			if dt != nil {
				kept = append(kept, d)
			}
		}
		t.DependsOn = kept
		if err := imp.target.Backend().Tasks().Save(p.project, t); err != nil {
			return err
		}
	}
	imp.pending = nil
	return nil
}

// requalify moves a same-project reference onto the new ticker, preserving
// the bare number. The zero ref stays zero.
func requalify(ref client.TaskID, ticker string) client.TaskID {
	if ref.IsZero() {
		return ref
	}
	return client.TaskRef{Project: ticker, ID: ref.ID}
}

// bareRef builds a reference from a bare id string, returning the zero ref
// for an empty id.
func bareRef(ticker, id string) client.TaskID {
	if id == "" {
		return client.TaskRef{}
	}
	return client.TaskRef{Project: ticker, ID: id}
}

func copyFile(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read %s: %w", src, err)
	}
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

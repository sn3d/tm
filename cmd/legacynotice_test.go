package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sn3d/tm/internal/app"
	"github.com/sn3d/tm/internal/client"
	"github.com/sn3d/tm/internal/scope"
)

// noticeFixture sets up a repo folder with legacy data and a target instance
// mapped to it, the shape warnUnmigratedLegacy inspects. It returns the repo
// path and the config.
//
// HOME is redirected so scope.LegacyProjectsDir resolves into the temp tree
// and nothing reads the author's real ~/.tm.
func noticeFixture(t *testing.T, legacyTasks [][3]string) (string, *client.Config) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)

	repo := t.TempDir()
	resolvedRepo, err := client.ExpandPath(repo)
	if err != nil {
		t.Fatal(err)
	}
	legacyDir := filepath.Join(home, ".tm", "projects", scope.SanitizePath(resolvedRepo))
	writeLegacyDB(t, legacyDir, legacyTasks)

	dbPath := filepath.Join(home, ".tm", "local.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &client.Config{
		Instances: map[string]client.Instance{
			"local": {Driver: client.DriverSQLite, Path: dbPath},
		},
		DefaultInstance: "local",
		Mappings:        map[string]string{resolvedRepo: "local/REPO"},
		Resolved: client.Resolved{
			Instance: "local",
			Project:  "repo",
			DBPath:   dbPath,
		},
	}
	return repo, cfg
}

// seedProject creates the target project so the notice has something to
// compare against, optionally with the given bare task ids already present.
func seedProject(t *testing.T, cfg *client.Config, ticker string, ids ...string) {
	t.Helper()
	c, err := app.NewInstanceClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Projects().Save(&client.Project{Ticker: ticker, DisplayName: ticker}); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		task := &client.Task{
			ID:      client.TaskRef{Project: ticker, ID: id},
			Subject: "already here " + id,
			State:   client.TaskStateTodo,
		}
		if err := c.Backend().Tasks().Save(ticker, task); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWarnUnmigratedLegacy_WarnsWhenTasksAreMissing(t *testing.T) {
	repo, cfg := noticeFixture(t, [][3]string{{"1", "first", ""}, {"2", "second", ""}})
	seedProject(t, cfg, "repo")

	var buf bytes.Buffer
	warnUnmigratedLegacy(&buf, cfg, repo, "list")

	out := buf.String()
	if !strings.Contains(out, "2 task(s)") {
		t.Errorf("notice should name the 2 missing tasks, got: %q", out)
	}
	if !strings.Contains(out, "tm migrate") {
		t.Errorf("notice should point at 'tm migrate', got: %q", out)
	}
}

// TestWarnUnmigratedLegacy_CountsOnlyMissing is the incremental half: a
// partially migrated project is reported by what it still lacks, not by the
// legacy store's total.
func TestWarnUnmigratedLegacy_CountsOnlyMissing(t *testing.T) {
	repo, cfg := noticeFixture(t, [][3]string{
		{"1", "first", ""}, {"2", "second", ""}, {"3", "third", ""},
	})
	seedProject(t, cfg, "repo", "1", "2")

	var buf bytes.Buffer
	warnUnmigratedLegacy(&buf, cfg, repo, "list")

	out := buf.String()
	if !strings.Contains(out, "1 task(s)") {
		t.Errorf("notice should count only the single missing task, got: %q", out)
	}
}

func TestWarnUnmigratedLegacy_SilentWhenFullyMigrated(t *testing.T) {
	repo, cfg := noticeFixture(t, [][3]string{{"1", "first", ""}, {"2", "second", ""}})
	seedProject(t, cfg, "repo", "1", "2")

	var buf bytes.Buffer
	warnUnmigratedLegacy(&buf, cfg, repo, "list")

	if buf.Len() != 0 {
		t.Errorf("a fully migrated folder must stay silent, got: %q", buf.String())
	}
}

// TestWarnUnmigratedLegacy_ArchivedCountsAsMigrated mirrors importAll: a task
// archived in the target would not be re-imported, so the notice must not
// claim it is missing.
func TestWarnUnmigratedLegacy_ArchivedCountsAsMigrated(t *testing.T) {
	repo, cfg := noticeFixture(t, [][3]string{{"1", "first", ""}})
	seedProject(t, cfg, "repo", "1")

	c, err := app.NewInstanceClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ArchiveTask(client.TaskRef{Project: "repo", ID: "1"}, true); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	warnUnmigratedLegacy(&buf, cfg, repo, "list")

	if buf.Len() != 0 {
		t.Errorf("an archived task is migrated; notice should be silent, got: %q", buf.String())
	}
}

// TestWarnUnmigratedLegacy_SkipsMCPAndMigrate guards the two commands that
// must never see it: mcp speaks JSON-RPC, migrate prints its own plan.
func TestWarnUnmigratedLegacy_SkipsMCPAndMigrate(t *testing.T) {
	repo, cfg := noticeFixture(t, [][3]string{{"1", "first", ""}})
	seedProject(t, cfg, "repo")

	for _, command := range []string{"mcp", "migrate", "help"} {
		var buf bytes.Buffer
		warnUnmigratedLegacy(&buf, cfg, repo, command)
		if buf.Len() != 0 {
			t.Errorf("%s must not print the notice, got: %q", command, buf.String())
		}
	}
	// Sanity: the same fixture does warn for an ordinary command, so the
	// silence above is the skip list and not a broken fixture.
	var buf bytes.Buffer
	warnUnmigratedLegacy(&buf, cfg, repo, "list")
	if buf.Len() == 0 {
		t.Error("fixture should warn for 'list'; the skip-list test proves nothing otherwise")
	}
}

func TestWarnUnmigratedLegacy_SilentWithoutLegacyData(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := t.TempDir()
	dbPath := filepath.Join(home, ".tm", "local.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &client.Config{
		Instances:       map[string]client.Instance{"local": {Driver: client.DriverSQLite, Path: dbPath}},
		DefaultInstance: "local",
		Resolved:        client.Resolved{Instance: "local", Project: "repo", DBPath: dbPath},
	}

	var buf bytes.Buffer
	warnUnmigratedLegacy(&buf, cfg, repo, "list")

	if buf.Len() != 0 {
		t.Errorf("a folder that never used the legacy layout must stay silent, got: %q", buf.String())
	}
}

// TestWarnUnmigratedLegacy_SilentWhenUnresolved: without a project there is
// nothing to compare against, and `tm init` already covers that case.
func TestWarnUnmigratedLegacy_SilentWhenUnresolved(t *testing.T) {
	repo, cfg := noticeFixture(t, [][3]string{{"1", "first", ""}})
	cfg.Resolved.Project = ""

	var buf bytes.Buffer
	warnUnmigratedLegacy(&buf, cfg, repo, "list")

	if buf.Len() != 0 {
		t.Errorf("an unresolved project must stay silent, got: %q", buf.String())
	}
}

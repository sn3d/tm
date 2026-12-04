// Package editor opens the user's $EDITOR with a YAML-frontmatter task
// template and parses the saved file back into task fields. It works like
// the message editor in `git commit`. `tm create`, `tm edit` and the
// `tm board` detail view use it.
package editor

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"gopkg.in/yaml.v3"
)

// descriptionPlaceholder is rendered into the template when the user hasn't
// prefilled a description. If the saved body matches it byte-for-byte (after
// trimming), we treat the description as empty. A user who legitimately types
// this exact string gets an empty description — accepted footgun.
const descriptionPlaceholder = "Describe the task here..."

// ErrNotTerminal is returned by EditTaskDraft when stdin is not a TTY, so
// scripted invocations get a clear error instead of a hung `vi`.
var ErrNotTerminal = errors.New("cannot open editor: stdin is not a terminal")

// TaskDraft is the result of an editor session: the fields the user filled
// into the template, ready to pass to Client.CreateTask or Client.EditTask.
// State is a free-form string here so this package stays independent of
// client.
type TaskDraft struct {
	Subject     string
	Description string
	Assigned    string
	State       string
	DependsOn   []string
	Parent      string
	Labels      []string
	Mode        string
}

type frontmatter struct {
	Subject   string   `yaml:"subject"`
	Assigned  string   `yaml:"assigned"`
	Parent    string   `yaml:"parent,omitempty"`
	State     string   `yaml:"state,omitempty"`
	Mode      string   `yaml:"mode,omitempty"`
	Labels    []string `yaml:"labels,omitempty"`
	DependsOn []string `yaml:"depends_on,omitempty"`
}

// EditTaskDraft opens the editor on a template filled from prefill and
// returns what the user saved. It blocks until the editor closes. Returns
// ErrNotTerminal if stdin is not a TTY.
func EditTaskDraft(prefill TaskDraft) (TaskDraft, error) {
	if !stdinIsTerminal() {
		return TaskDraft{}, ErrNotTerminal
	}
	cmd, finish, err := TaskDraftCommand(prefill)
	if err != nil {
		return TaskDraft{}, err
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return finish(cmd.Run())
}

// TaskDraftCommand is the non-blocking form of EditTaskDraft, for callers
// that must run the editor themselves, like the TUI with tea.ExecProcess.
// The returned command has no stdin/stdout attached; the caller does that.
// Always call finish with the run error: it parses the saved template and
// deletes the temp file.
func TaskDraftCommand(prefill TaskDraft) (*exec.Cmd, func(runErr error) (TaskDraft, error), error) {
	f, err := os.CreateTemp("", "tm-task-*.md")
	if err != nil {
		return nil, nil, fmt.Errorf("create temp file: %w", err)
	}
	path := f.Name()

	if _, err := f.WriteString(renderTemplate(prefill)); err != nil {
		f.Close()
		os.Remove(path)
		return nil, nil, fmt.Errorf("write template: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return nil, nil, fmt.Errorf("close template: %w", err)
	}

	// $EDITOR often has arguments, e.g. `code --wait`, so the shell splits
	// it. Only the path is quoted.
	editor := resolveEditor()
	cmd := exec.Command("sh", "-c", fmt.Sprintf("%s %s", editor, shellQuote(path)))
	finish := func(runErr error) (TaskDraft, error) {
		defer os.Remove(path)
		if runErr != nil {
			return TaskDraft{}, fmt.Errorf("editor %q exited with error: %w", editor, runErr)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return TaskDraft{}, fmt.Errorf("read saved template: %w", err)
		}
		return parseTemplate(content)
	}
	return cmd, finish, nil
}

func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func renderTemplate(d TaskDraft) string {
	description := d.Description
	if description == "" {
		description = descriptionPlaceholder
	}
	assigned := d.Assigned
	if assigned == "" {
		assigned = "me"
	}
	mode := d.Mode
	if mode == "" {
		mode = "standard"
	}
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "subject: %s\n", d.Subject)
	fmt.Fprintf(&b, "assigned: %s\n", assigned)
	fmt.Fprintf(&b, "parent: %q  # parent task ID; empty = top-level task\n", d.Parent)
	if d.State != "" {
		fmt.Fprintf(&b, "state: %s  # draft | todo | in_progress | blocked | in_review | done | cancelled\n", d.State)
	}
	fmt.Fprintf(&b, "mode: %s  # standard | planning\n", mode)
	if len(d.Labels) > 0 {
		b.WriteString("labels:  # free-form tags, e.g. bug, chore, area:auth\n")
		for _, l := range d.Labels {
			fmt.Fprintf(&b, "  - %s\n", l)
		}
	} else {
		b.WriteString("labels: []  # free-form tags, e.g. [bug, chore, area:auth]\n")
	}
	if len(d.DependsOn) > 0 {
		b.WriteString("depends_on:  # task IDs this task waits on\n")
		for _, dep := range d.DependsOn {
			fmt.Fprintf(&b, "  - %s\n", dep)
		}
	} else {
		b.WriteString("depends_on: []  # task IDs this task waits on, e.g. [ABC-1, ABC-2]\n")
	}
	b.WriteString("---\n")
	b.WriteString(description)
	b.WriteString("\n")
	return b.String()
}

// resolveEditor returns $VISUAL, then $EDITOR, then `vi`, the same order
// as git.
func resolveEditor() string {
	if e := os.Getenv("VISUAL"); e != "" {
		return e
	}
	if e := os.Getenv("EDITOR"); e != "" {
		return e
	}
	return "vi"
}

// shellQuote wraps s in POSIX single quotes, escaping any embedded single
// quotes via the standard `'\”` trick. Safe against $, backticks, \, etc.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func parseTemplate(content []byte) (TaskDraft, error) {
	const fence = "---"
	normalized := bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	rest, ok := bytes.CutPrefix(bytes.TrimLeft(normalized, " \t\n"), []byte(fence))
	if !ok {
		return TaskDraft{}, fmt.Errorf("missing opening frontmatter fence %q", fence)
	}
	rest = bytes.TrimLeft(rest, " \t\n")
	fmYAML, afterFence, ok := bytes.Cut(rest, []byte("\n"+fence))
	if !ok {
		return TaskDraft{}, fmt.Errorf("missing closing frontmatter fence %q", fence)
	}
	body := afterFence
	if i := bytes.IndexByte(body, '\n'); i >= 0 {
		body = body[i+1:]
	} else {
		body = nil
	}

	var fm frontmatter
	if err := yaml.Unmarshal(fmYAML, &fm); err != nil {
		return TaskDraft{}, fmt.Errorf("parse frontmatter: %w", err)
	}
	description := strings.TrimSpace(string(body))
	if description == descriptionPlaceholder {
		description = ""
	}
	deps := trimList(fm.DependsOn)
	labels := trimList(fm.Labels)
	return TaskDraft{
		Subject:     strings.TrimSpace(fm.Subject),
		Description: description,
		Assigned:    strings.TrimSpace(fm.Assigned),
		State:       strings.TrimSpace(fm.State),
		DependsOn:   deps,
		Parent:      strings.TrimSpace(fm.Parent),
		Labels:      labels,
		Mode:        strings.TrimSpace(fm.Mode),
	}, nil
}

func trimList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

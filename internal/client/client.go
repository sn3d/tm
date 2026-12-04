package client

import (
	"fmt"
	"log"
	"reflect"
	"slices"
	"time"
)

// Client is the facade that agents and the CLI use. It is bound to one
// project, so methods such as CreateTask and Inbox need no project argument.
// Its backend covers the whole instance, so InboxAll and JournalAll can read
// all projects.
type Client struct {
	backend Backend
	actor   string
	project string // canonical lowercase ticker
}

// Option configures a Client at construction time.
type Option func(*Client)

// WithActor sets the actor of every event the Client emits. An empty actor
// gives ActorSystem.
func WithActor(actor string) Option {
	return func(c *Client) {
		if actor == "" {
			actor = ActorSystem
		}
		c.actor = actor
	}
}

// WithProject binds the Client to a project. An empty or invalid ticker
// leaves the Client unbound, and then single-project methods return an error.
func WithProject(ticker string) Option {
	return func(c *Client) {
		if ticker == "" {
			return
		}
		if canon, err := CanonicalTicker(ticker); err == nil {
			c.project = canon
		}
	}
}

func New(backend Backend, opts ...Option) *Client {
	c := &Client{backend: backend, actor: ActorSystem}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Actor returns the actor of the events this Client emits.
func (c *Client) Actor() string {
	return c.actor
}

// Project returns the bound ticker, or "" when the Client is unbound.
func (c *Client) Project() string {
	return c.project
}

// As returns a copy of the Client that emits events as actor. An empty actor
// gives ActorSystem.
func (c *Client) As(actor string) *Client {
	if actor == "" {
		actor = ActorSystem
	}
	return &Client{backend: c.backend, actor: actor, project: c.project}
}

// ForProject returns a copy of the Client bound to another project in the
// same instance. It does not check that the project exists.
func (c *Client) ForProject(ticker string) (*Client, error) {
	canon, err := CanonicalTicker(ticker)
	if err != nil {
		return nil, err
	}
	return &Client{backend: c.backend, actor: c.actor, project: canon}, nil
}

// Projects returns the project repository of the instance.
func (c *Client) Projects() ProjectsRepository {
	return c.backend.Projects()
}

// requireProject returns the bound project. Without it, a query for an
// unmapped folder would silently return nothing.
func (c *Client) requireProject() (string, error) {
	if c.project == "" {
		return "", fmt.Errorf("no TM project selected; run 'tm init' here or in a parent directory, or pass --project TICKER")
	}
	return c.project, nil
}

func (c *Client) ref(id string) (TaskRef, error) {
	project, err := c.requireProject()
	if err != nil {
		return TaskRef{}, err
	}
	return TaskRef{Project: project, ID: id}, nil
}

// ParseRef is ParseTaskRef with the Client's project as default, so "42"
// means task 42 in this project.
func (c *Client) ParseRef(s string) (TaskRef, error) {
	return ParseTaskRef(s, c.project)
}

// CreateTask adds a task to the Client's project in TaskStateDefault and
// returns its ref. Parent and dependencies must be existing tasks in the
// same project.
func (c *Client) CreateTask(in CreateTaskInput) (TaskID, error) {
	project, err := c.requireProject()
	if err != nil {
		return TaskRef{}, err
	}
	if err := c.validateSameProject(in.DependsOn, in.ParentID); err != nil {
		return TaskRef{}, err
	}
	if err := c.validateDependencies(TaskRef{}, in.DependsOn); err != nil {
		return TaskRef{}, err
	}
	if err := c.validateParent(TaskRef{}, in.ParentID); err != nil {
		return TaskRef{}, err
	}
	mode := in.Mode
	if mode == "" {
		mode = TaskModeDefault
	}
	t := Task{
		Subject:       in.Subject,
		Description:   in.Description,
		State:         TaskStateDefault,
		AssignedAgent: in.AssignedAgent,
		DependsOn:     in.DependsOn,
		ParentID:      in.ParentID,
		Labels:        in.Labels,
		Mode:          mode,
	}
	if err := c.backend.Tasks().Save(project, &t); err != nil {
		return TaskRef{}, fmt.Errorf("save task: %w", err)
	}
	payload := map[string]any{"subject": in.Subject}
	if in.AssignedAgent != "" {
		payload["assigned_agent"] = in.AssignedAgent
	}
	if !in.ParentID.IsZero() {
		payload["parent_id"] = in.ParentID.String()
	}
	if len(in.DependsOn) > 0 {
		payload["depends_on"] = FormatTaskRefs(in.DependsOn)
	}
	if len(in.Labels) > 0 {
		payload["labels"] = append([]string(nil), in.Labels...)
	}
	if mode != TaskModeDefault {
		payload["mode"] = string(mode)
	}
	c.emit(&Event{Kind: EventTaskCreated, TaskID: t.ID, Payload: payload})
	return t.ID, nil
}

// validateSameProject rejects parent and dependency links to other projects.
// It gives a clear error, not a vague "task not found".
func (c *Client) validateSameProject(deps []TaskID, parent TaskID) error {
	project, err := c.requireProject()
	if err != nil {
		return err
	}
	if !parent.IsZero() && parent.Project != project {
		return fmt.Errorf("parent %s is in another project; parent links must stay within %s", parent, project)
	}
	for _, d := range deps {
		if !d.IsZero() && d.Project != project {
			return fmt.Errorf("dependency %s is in another project; dependencies must stay within %s", d, project)
		}
	}
	return nil
}

// EditTask replaces all fields of the task with the values in `in` (see
// EditTaskInput). The task must be in the Client's project. Parent and
// dependencies must be existing tasks in the same project, and dependencies
// must not make a cycle. It returns a NotFoundError when the task does not
// exist.
func (c *Client) EditTask(ref TaskID, in EditTaskInput) error {
	project, err := c.requireProject()
	if err != nil {
		return err
	}
	if ref.Project != project {
		return fmt.Errorf("task %s is not in the selected project %s", ref, project)
	}
	t, err := c.backend.Tasks().GetByID(ref)
	if err != nil {
		return fmt.Errorf("load task %s: %w", ref, err)
	}
	if t == nil {
		return &NotFoundError{Resource: "task", ID: ref.String()}
	}
	if err := c.validateSameProject(in.DependsOn, in.ParentID); err != nil {
		return err
	}
	if err := c.validateDependencies(ref, in.DependsOn); err != nil {
		return err
	}
	if err := c.validateParent(ref, in.ParentID); err != nil {
		return err
	}
	mode := in.Mode
	if mode == "" {
		mode = TaskModeDefault
	}
	prev := *t
	prev.DependsOn = append([]TaskID(nil), t.DependsOn...)
	prev.Labels = append([]string(nil), t.Labels...)
	t.Subject = in.Subject
	t.Description = in.Description
	t.State = in.State
	t.AssignedAgent = in.AssignedAgent
	t.DependsOn = in.DependsOn
	t.ParentID = in.ParentID
	t.Labels = in.Labels
	t.Mode = mode
	if err := c.backend.Tasks().Save(project, t); err != nil {
		return fmt.Errorf("save task %s: %w", ref, err)
	}
	c.emitTaskEditEvents(prev, *t)
	return nil
}

// emitTaskEditEvents emits one event for each kind of change. Each field has
// its own kind, so readers can filter by kind and not read payloads.
func (c *Client) emitTaskEditEvents(prev, next Task) {
	if prev.Subject != next.Subject || prev.Description != next.Description {
		from := map[string]any{}
		to := map[string]any{}
		if prev.Subject != next.Subject {
			from["subject"] = prev.Subject
			to["subject"] = next.Subject
		}
		if prev.Description != next.Description {
			from["description"] = prev.Description
			to["description"] = next.Description
		}
		c.emit(&Event{Kind: EventTaskEdited, TaskID: next.ID, Payload: map[string]any{"from": from, "to": to}})
	}
	if prev.State != next.State {
		c.emit(&Event{Kind: EventTaskStateChanged, TaskID: next.ID, Payload: map[string]any{
			"from": string(prev.State), "to": string(next.State),
		}})
	}
	if prev.AssignedAgent != next.AssignedAgent {
		c.emit(&Event{Kind: EventTaskAssigned, TaskID: next.ID, Payload: map[string]any{
			"from": prev.AssignedAgent, "to": next.AssignedAgent,
		}})
	}
	if !equalIDs(prev.DependsOn, next.DependsOn) {
		c.emit(&Event{Kind: EventTaskDependsOnChanged, TaskID: next.ID, Payload: map[string]any{
			"from": FormatTaskRefs(prev.DependsOn),
			"to":   FormatTaskRefs(next.DependsOn),
		}})
	}
	if prev.ParentID != next.ParentID {
		c.emit(&Event{Kind: EventTaskParentChanged, TaskID: next.ID, Payload: map[string]any{
			"from": prev.ParentID.String(), "to": next.ParentID.String(),
		}})
	}
	if !equalStrings(prev.Labels, next.Labels) {
		c.emit(&Event{Kind: EventTaskLabelsChanged, TaskID: next.ID, Payload: map[string]any{
			"from": append([]string(nil), prev.Labels...),
			"to":   append([]string(nil), next.Labels...),
		}})
	}
	if prev.Mode != next.Mode {
		c.emit(&Event{Kind: EventTaskModeChanged, TaskID: next.ID, Payload: map[string]any{
			"from": string(prev.Mode), "to": string(next.Mode),
		}})
	}
}

func equalStrings(a, b []string) bool { return reflect.DeepEqual(a, b) }

func equalIDs(a, b []TaskID) bool { return reflect.DeepEqual(a, b) }

// validateParent accepts a zero parentRef (top-level task).
func (c *Client) validateParent(selfRef, parentRef TaskID) error {
	if parentRef.IsZero() {
		return nil
	}
	if parentRef == selfRef {
		return fmt.Errorf("task %s cannot be its own parent", selfRef)
	}
	p, err := c.backend.Tasks().GetByID(parentRef)
	if err != nil {
		return fmt.Errorf("check parent %s: %w", parentRef, err)
	}
	if p == nil {
		return &NotFoundError{Resource: "task", ID: parentRef.String()}
	}
	return nil
}

// validateDependencies checks that deps are existing tasks with no empty,
// duplicate or self entries, and that they make no cycle. A zero selfRef
// (a new task) skips the cycle check, because no task can depend on it yet.
func (c *Client) validateDependencies(selfRef TaskID, deps []TaskID) error {
	if len(deps) == 0 {
		return nil
	}
	seen := make(map[TaskID]struct{}, len(deps))
	for _, d := range deps {
		if d.IsZero() {
			return fmt.Errorf("invalid dependency: empty task reference")
		}
		if d == selfRef {
			return fmt.Errorf("task %s cannot depend on itself", selfRef)
		}
		if _, dup := seen[d]; dup {
			return fmt.Errorf("duplicate dependency %s", d)
		}
		seen[d] = struct{}{}
		t, err := c.backend.Tasks().GetByID(d)
		if err != nil {
			return fmt.Errorf("check dependency %s: %w", d, err)
		}
		if t == nil {
			return &NotFoundError{Resource: "task", ID: d.String()}
		}
	}
	if selfRef.IsZero() {
		return nil
	}
	return c.detectCycle(selfRef, deps)
}

// detectCycle returns an error when selfRef is reachable from any of deps.
func (c *Client) detectCycle(selfRef TaskID, deps []TaskID) error {
	visited := map[TaskID]struct{}{}
	var walk func(TaskID) error
	walk = func(ref TaskID) error {
		if ref == selfRef {
			return fmt.Errorf("dependency cycle: task %s would depend on itself transitively", selfRef)
		}
		if _, ok := visited[ref]; ok {
			return nil
		}
		visited[ref] = struct{}{}
		t, err := c.backend.Tasks().GetByID(ref)
		if err != nil {
			return fmt.Errorf("walk dependency %s: %w", ref, err)
		}
		if t == nil {
			return nil
		}
		for _, next := range t.DependsOn {
			if err := walk(next); err != nil {
				return err
			}
		}
		return nil
	}
	for _, d := range deps {
		if err := walk(d); err != nil {
			return err
		}
	}
	return nil
}

// ListTasks returns the project's tasks that match filter. It does not fill
// Description.
func (c *Client) ListTasks(filter ArchivedFilter) ([]Task, error) {
	project, err := c.requireProject()
	if err != nil {
		return nil, err
	}
	all, err := c.backend.Tasks().GetAll(project)
	if err != nil {
		return nil, err
	}
	return applyArchivedFilter(all, filter), nil
}

// applyArchivedFilter returns a new slice and does not change in.
func applyArchivedFilter(in []Task, f ArchivedFilter) []Task {
	out := make([]Task, 0, len(in))
	for _, t := range in {
		if f.keep(t) {
			out = append(out, t)
		}
	}
	return out
}

// GetTask returns the task with Description filled, or a NotFoundError.
func (c *Client) GetTask(ref TaskID) (*Task, error) {
	t, err := c.backend.Tasks().GetByID(ref)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, &NotFoundError{Resource: "task", ID: ref.String()}
	}
	return t, nil
}

// GetTaskComments returns the task's comments, oldest first, or a
// NotFoundError when the task does not exist.
func (c *Client) GetTaskComments(ref TaskID) ([]Comment, error) {
	t, err := c.backend.Tasks().GetByID(ref)
	if err != nil {
		return nil, fmt.Errorf("load task %s: %w", ref, err)
	}
	if t == nil {
		return nil, &NotFoundError{Resource: "task", ID: ref.String()}
	}
	comments, err := c.backend.Comments().GetForTask(ref)
	if err != nil {
		return nil, fmt.Errorf("load comments for task %s: %w", ref, err)
	}
	return comments, nil
}

// AddTaskComment adds a comment by `who` to the task. It returns a
// NotFoundError when the task does not exist.
func (c *Client) AddTaskComment(ref TaskID, who string, comment string) error {
	t, err := c.backend.Tasks().GetByID(ref)
	if err != nil {
		return fmt.Errorf("load task %s: %w", ref, err)
	}
	if t == nil {
		return &NotFoundError{Resource: "task", ID: ref.String()}
	}
	cm := Comment{Who: who, Comment: comment}
	if err := c.backend.Comments().Add(ref, &cm); err != nil {
		return fmt.Errorf("add comment to task %s: %w", ref, err)
	}
	c.emit(&Event{Kind: EventTaskCommented, TaskID: ref, Payload: map[string]any{
		"comment_id": cm.ID, "who": who,
	}})
	return nil
}

// GetTasksByLabel returns the project's tasks that have label and match
// filter. An empty label returns nil; use ListTasks for all tasks.
func (c *Client) GetTasksByLabel(label string, filter ArchivedFilter) ([]Task, error) {
	if label == "" {
		return nil, nil
	}
	project, err := c.requireProject()
	if err != nil {
		return nil, err
	}
	all, err := c.backend.Tasks().GetAll(project)
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(all))
	for _, t := range all {
		if !slices.Contains(t.Labels, label) {
			continue
		}
		if !filter.keep(t) {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// GetTasksByParent returns the children of ref that match filter. A zero
// ref returns the project's top-level tasks. It returns a NotFoundError when
// a non-zero ref does not exist.
func (c *Client) GetTasksByParent(ref TaskID, filter ArchivedFilter) ([]Task, error) {
	project, err := c.requireProject()
	if err != nil {
		return nil, err
	}
	lookup := ref
	if ref.IsZero() {
		lookup = TaskRef{Project: project}
	} else {
		p, err := c.backend.Tasks().GetByID(ref)
		if err != nil {
			return nil, fmt.Errorf("load parent task %s: %w", ref, err)
		}
		if p == nil {
			return nil, &NotFoundError{Resource: "task", ID: ref.String()}
		}
	}
	tasks, err := c.backend.Tasks().GetByParent(lookup)
	if err != nil {
		return nil, fmt.Errorf("load tasks for parent %s: %w", ref, err)
	}
	return applyArchivedFilter(tasks, filter), nil
}

// ArchiveTask hides the task. When cascade is true, it also archives all
// descendants. It returns the number of descendants it archived, not counting
// the task. It does nothing and emits no event when the task is already
// archived. It does not change State.
func (c *Client) ArchiveTask(ref TaskID, cascade bool) (int, error) {
	project, err := c.requireProject()
	if err != nil {
		return 0, err
	}
	t, err := c.backend.Tasks().GetByID(ref)
	if err != nil {
		return 0, fmt.Errorf("load task %s: %w", ref, err)
	}
	if t == nil {
		return 0, &NotFoundError{Resource: "task", ID: ref.String()}
	}
	if t.ArchivedAt != nil {
		return 0, nil
	}

	now := time.Now().UTC()
	t.ArchivedAt = &now
	if err := c.backend.Tasks().Save(project, t); err != nil {
		return 0, fmt.Errorf("save task %s: %w", ref, err)
	}

	cascaded := 0
	if cascade {
		descendants, err := c.collectDescendants(ref)
		if err != nil {
			return 0, err
		}
		for i := range descendants {
			if descendants[i].ArchivedAt != nil {
				continue
			}
			descendants[i].ArchivedAt = &now
			// GetByParent does not fill Description, so load it. Otherwise
			// Save would delete it.
			body, err := c.backend.Descriptions().Get(descendants[i].ID)
			if err != nil {
				return 0, fmt.Errorf("load description for %s: %w", descendants[i].ID, err)
			}
			descendants[i].Description = body
			if err := c.backend.Tasks().Save(project, &descendants[i]); err != nil {
				return 0, fmt.Errorf("save descendant task %s: %w", descendants[i].ID, err)
			}
			cascaded++
		}
	}

	c.emit(&Event{Kind: EventTaskArchived, TaskID: ref, Payload: map[string]any{
		"archived_at":   now.Format(time.RFC3339Nano),
		"cascade_count": cascaded,
	}})
	return cascaded, nil
}

// UnarchiveTask unarchives only this task, not its descendants. It does
// nothing and emits no event when the task is not archived.
func (c *Client) UnarchiveTask(ref TaskID) error {
	project, err := c.requireProject()
	if err != nil {
		return err
	}
	t, err := c.backend.Tasks().GetByID(ref)
	if err != nil {
		return fmt.Errorf("load task %s: %w", ref, err)
	}
	if t == nil {
		return &NotFoundError{Resource: "task", ID: ref.String()}
	}
	if t.ArchivedAt == nil {
		return nil
	}
	t.ArchivedAt = nil
	if err := c.backend.Tasks().Save(project, t); err != nil {
		return fmt.Errorf("save task %s: %w", ref, err)
	}
	c.emit(&Event{Kind: EventTaskUnarchived, TaskID: ref, Payload: map[string]any{}})
	return nil
}

// collectDescendants returns all descendants of root, without root. The
// visited set stops a loop if the parent links ever form a cycle.
func (c *Client) collectDescendants(root TaskID) ([]Task, error) {
	var out []Task
	visited := map[TaskID]struct{}{root: {}}
	queue := []TaskID{root}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		children, err := c.backend.Tasks().GetByParent(parent)
		if err != nil {
			return nil, fmt.Errorf("load children of %s: %w", parent, err)
		}
		for _, child := range children {
			if _, seen := visited[child.ID]; seen {
				continue
			}
			visited[child.ID] = struct{}{}
			out = append(out, child)
			queue = append(queue, child.ID)
		}
	}
	return out, nil
}

// ListEvents returns events that match filter, newest first. When
// filter.Project is empty, it uses the Client's project.
func (c *Client) ListEvents(filter EventFilter) ([]Event, error) {
	if filter.Project == "" {
		project, err := c.requireProject()
		if err != nil {
			return nil, err
		}
		filter.Project = project
	}
	events, err := c.backend.Events().List(filter)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	return events, nil
}

// emit writes the event to the journal. It only logs an error, because a
// journal failure must not fail a change that is already saved.
func (c *Client) emit(e *Event) {
	e.Actor = c.actor
	if e.Project == "" {
		// Use the task's project, because the task can be in a project
		// other than the Client's.
		if !e.TaskID.IsZero() {
			e.Project = e.TaskID.Project
		} else {
			e.Project = c.project
		}
	}
	if err := c.backend.Events().Append(e); err != nil {
		log.Printf("journal append failed (kind=%s task=%s): %v",
			e.Kind, e.TaskID, err)
	}
}

type NotFoundError struct {
	Resource string
	ID       string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s with ID %s not found", e.Resource, e.ID)
}

// ParseRefs is ParseTaskRefs with the Client's project as default.
func (c *Client) ParseRefs(in []string) ([]TaskRef, error) {
	return ParseTaskRefs(in, c.project)
}

// Backend returns the repositories directly, with no checks and no events.
// `tm migrate` uses it to copy rows as they are. Other callers should use the
// Client methods.
func (c *Client) Backend() Backend {
	return c.backend
}

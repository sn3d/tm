package client

import (
	"fmt"
	"time"
)

type Task struct {
	ID            TaskID
	Subject       string
	Description   string
	State         TaskState
	AssignedAgent string
	DependsOn     []TaskID
	// ParentID is zero for a top-level task. A parent is always in the same
	// project.
	ParentID  TaskID
	Labels    []string
	Mode      TaskMode
	CreatedAt time.Time
	UpdatedAt time.Time
	// ArchivedAt hides the task from default lists and the inbox when not
	// nil. Archive does not change State or dependencies.
	ArchivedAt *time.Time
}

// TaskMode tells UIs how to show and filter a task. It does not change the
// workflow. TaskModePlanning marks a plan, which usually has child tasks.
type TaskMode string

const (
	TaskModeStandard TaskMode = "standard"
	TaskModePlanning TaskMode = "planning"
)

// TaskModeDefault is the mode of a new task when no mode is set.
const TaskModeDefault = TaskModeStandard

// TaskModes lists all valid modes.
var TaskModes = []TaskMode{
	TaskModeStandard,
	TaskModePlanning,
}

func (m TaskMode) String() string { return string(m) }

func (m TaskMode) Valid() bool {
	switch m {
	case TaskModeStandard, TaskModePlanning:
		return true
	}
	return false
}

// ParseTaskMode returns TaskModeDefault for "", and an error for an unknown
// mode.
func ParseTaskMode(s string) (TaskMode, error) {
	if s == "" {
		return TaskModeDefault, nil
	}
	m := TaskMode(s)
	if !m.Valid() {
		return "", fmt.Errorf("invalid task mode: %q", s)
	}
	return m, nil
}

// CreateTaskInput holds the fields for Client.CreateTask. A zero field means
// "not set": no assignee, no parent, no dependencies, no labels, default mode.
type CreateTaskInput struct {
	Subject       string
	Description   string
	AssignedAgent string
	DependsOn     []TaskID
	ParentID      TaskID
	Labels        []string
	Mode          TaskMode
}

// EditTaskInput holds the fields for Client.EditTask. EditTask replaces every
// field, so a nil Labels clears the labels. To change only some fields, read
// the task first and pass the merged values.
type EditTaskInput struct {
	Subject       string
	Description   string
	State         TaskState
	AssignedAgent string
	DependsOn     []TaskID
	ParentID      TaskID
	Labels        []string
	Mode          TaskMode
}

type TasksRepository interface {
	// Save inserts the task when t.ID.ID is empty, and writes the new ref
	// into t.ID. Otherwise it replaces the task. It keeps CreatedAt from the
	// insert and sets UpdatedAt on every save. It saves the task and its
	// description together in one transaction.
	Save(project string, t *Task) (err error)

	// GetByID returns (nil, nil) when the task does not exist. It fills
	// Description.
	GetByID(ref TaskID) (t *Task, err error)

	// GetAll returns all tasks in the project, newest UpdatedAt first, then
	// by ID. It does not fill Description, because lists do not need it.
	GetAll(project string) (t []Task, err error)

	// GetByParent returns the children of parentRef, sorted like GetAll.
	// A ref with only Project set returns the top-level tasks. It does not
	// fill Description.
	GetByParent(parentRef TaskID) (t []Task, err error)
}

// DescriptionsRepository stores task descriptions (markdown) apart from the
// tasks, so list queries stay small. A task with no description has no row.
type DescriptionsRepository interface {
	// Get returns "" when the task has no description.
	Get(ref TaskID) (body string, err error)
	// Set with "" deletes the row.
	Set(ref TaskID, body string) (err error)
}

// TaskState is the lifecycle state of a task.
type TaskState string

const (
	// TaskStateDraft is for a task that is not ready to start, such as a
	// plan in progress.
	TaskStateDraft      TaskState = "draft"
	TaskStateTodo       TaskState = "todo"
	TaskStateInProgress TaskState = "in_progress"
	TaskStateBlocked    TaskState = "blocked"
	TaskStateInReview   TaskState = "in_review"
	TaskStateDone       TaskState = "done"
	TaskStateCancelled  TaskState = "cancelled"
)

// TaskStateDefault is the state of a new task.
const TaskStateDefault = TaskStateTodo

// TaskStates lists all valid states, in a fixed order.
var TaskStates = []TaskState{
	TaskStateDraft,
	TaskStateTodo,
	TaskStateInProgress,
	TaskStateBlocked,
	TaskStateInReview,
	TaskStateDone,
	TaskStateCancelled,
}

func (s TaskState) String() string { return string(s) }

func (s TaskState) Valid() bool {
	switch s {
	case TaskStateDraft, TaskStateTodo, TaskStateInProgress, TaskStateBlocked,
		TaskStateInReview, TaskStateDone, TaskStateCancelled:
		return true
	}
	return false
}

func (s TaskState) Category() Category {
	switch s {
	case TaskStateDraft, TaskStateTodo:
		return CategoryOpen
	case TaskStateInProgress, TaskStateBlocked, TaskStateInReview:
		return CategoryActive
	case TaskStateDone:
		return CategoryDone
	case TaskStateCancelled:
		return CategoryCancelled
	}
	return CategoryOpen
}

// ParseTaskState returns an error when s is not in TaskStates.
func ParseTaskState(s string) (TaskState, error) {
	ts := TaskState(s)
	if !ts.Valid() {
		return "", fmt.Errorf("invalid task state: %q", s)
	}
	return ts, nil
}

// ArchivedFilter narrows list queries by archive state.
type ArchivedFilter string

const (
	ArchivedActive ArchivedFilter = "active"   // exclude archived (default)
	ArchivedOnly   ArchivedFilter = "archived" // only archived
	ArchivedAll    ArchivedFilter = "all"      // include both
)

// ArchivedFilterDefault hides archived tasks.
const ArchivedFilterDefault = ArchivedActive

// ParseArchivedFilter returns ArchivedFilterDefault for "".
func ParseArchivedFilter(s string) (ArchivedFilter, error) {
	if s == "" {
		return ArchivedFilterDefault, nil
	}
	f := ArchivedFilter(s)
	switch f {
	case ArchivedActive, ArchivedOnly, ArchivedAll:
		return f, nil
	}
	return "", fmt.Errorf("invalid archived filter: %q (want active|archived|all)", s)
}

func (f ArchivedFilter) keep(t Task) bool {
	switch f {
	case ArchivedOnly:
		return t.ArchivedAt != nil
	case ArchivedAll:
		return true
	default:
		return t.ArchivedAt == nil
	}
}

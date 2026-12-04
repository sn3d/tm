package client

import "time"

// EventKind is the type of an Event, in the form "<entity>.<verb>".
type EventKind string

const (
	EventTaskCreated          EventKind = "task.created"
	EventTaskEdited           EventKind = "task.edited"
	EventTaskStateChanged     EventKind = "task.state_changed"
	EventTaskAssigned         EventKind = "task.assigned"
	EventTaskDependsOnChanged EventKind = "task.depends_on_changed"
	EventTaskParentChanged    EventKind = "task.parent_changed"
	EventTaskLabelsChanged    EventKind = "task.labels_changed"
	EventTaskModeChanged      EventKind = "task.mode_changed"
	EventTaskArchived         EventKind = "task.archived"
	EventTaskUnarchived       EventKind = "task.unarchived"
	EventTaskCommented        EventKind = "task.commented"
)

// ActorSystem is the Actor that events get when no actor is configured.
const ActorSystem = "system"

// Event is one entry in the append-only journal. It records who did what and
// when. The task row, not the journal, is the source of truth.
type Event struct {
	ID        string // ULID, sortable by time
	Timestamp time.Time
	Actor     string
	Kind      EventKind
	// Project is the canonical ticker. It is not a foreign key, so the
	// journal stays when a project is removed.
	Project string
	TaskID  TaskID
	Payload map[string]any // depends on Kind
}

// EventFilter narrows EventsRepository.List. Zero fields are ignored. Set
// fields must all match; Kinds matches any of its values.
type EventFilter struct {
	// Project empty means all projects in the instance.
	Project string
	TaskID  TaskID
	Actor   string
	Kinds   []EventKind
	Since   time.Time // exclusive lower bound
	Until   time.Time // exclusive upper bound (zero = no upper bound)
	Limit   int       // 0 = no limit
}

// EventsRepository stores the journal.
type EventsRepository interface {
	// Append sets e.ID and e.Timestamp (now) when empty, and stores the
	// event. Backends must not change other fields.
	Append(e *Event) error
	// List returns events matching the filter, newest first.
	List(filter EventFilter) ([]Event, error)
}

package client

import (
	"fmt"
	"time"
)

// TimesheetActivity is a milestone in a task's life, made from a journal
// event. Only a change to in_progress ("started") or to done or cancelled
// ("finished") counts as a state milestone.
type TimesheetActivity string

const (
	ActivityCreated   TimesheetActivity = "created"
	ActivityStarted   TimesheetActivity = "started"
	ActivityFinished  TimesheetActivity = "finished"
	ActivityCommented TimesheetActivity = "commented"
)

// TimesheetEntry is one line of the activity log, made from one Event.
type TimesheetEntry struct {
	Timestamp   time.Time
	Activity    TimesheetActivity
	TaskID      TaskID
	TaskSubject string // "" when the task cannot be loaded
	Actor       string
	// Detail is the final state for ActivityFinished, the comment text for
	// ActivityCommented, and empty for other activities.
	Detail string
}

// TimesheetEntryView is the JSON form of a TimesheetEntry. The CLI and the
// MCP tool both use it, so their output stays the same.
type TimesheetEntryView struct {
	Timestamp   string `json:"ts"`
	Activity    string `json:"activity"`
	TaskID      string `json:"task_id"`
	TaskSubject string `json:"task_subject"`
	Actor       string `json:"actor"`
	Detail      string `json:"detail,omitempty"`
}

// ViewTimesheetEntry formats Timestamp as RFC3339Nano.
func ViewTimesheetEntry(e TimesheetEntry) TimesheetEntryView {
	return TimesheetEntryView{
		Timestamp:   e.Timestamp.Format(time.RFC3339Nano),
		Activity:    string(e.Activity),
		TaskID:      e.TaskID.String(),
		TaskSubject: e.TaskSubject,
		Actor:       e.Actor,
		Detail:      e.Detail,
	}
}

// ViewTimesheetEntries calls ViewTimesheetEntry for each entry.
func ViewTimesheetEntries(entries []TimesheetEntry) []TimesheetEntryView {
	views := make([]TimesheetEntryView, len(entries))
	for i, e := range entries {
		views[i] = ViewTimesheetEntry(e)
	}
	return views
}

// CurrentWeek returns the week that contains now, from Monday 00:00 to the
// next Monday 00:00 (not included), in the location of now.
func CurrentWeek(now time.Time) (from, to time.Time) {
	// Go's week starts on Sunday; make Monday 0.
	offset := (int(now.Weekday()) + 6) % 7
	y, m, d := now.Date()
	from = time.Date(y, m, d, 0, 0, 0, 0, now.Location()).AddDate(0, 0, -offset)
	to = from.AddDate(0, 0, 7)
	return from, to
}

// ResolveTimesheetRange returns the [from, to) window for the CLI and MCP.
// It starts with CurrentWeek, moves back one week when lastWeek is true, and
// then replaces each side with since or until when it is not nil.
func ResolveTimesheetRange(now time.Time, lastWeek bool, since, until *time.Time) (from, to time.Time) {
	from, to = CurrentWeek(now)
	if lastWeek {
		from = from.AddDate(0, 0, -7)
		to = to.AddDate(0, 0, -7)
	}
	if since != nil {
		from = *since
	}
	if until != nil {
		to = *until
	}
	return from, to
}

// Timesheet returns the project's milestones in [from, to), oldest first.
// An empty actor means all actors. When a task or comment cannot be loaded,
// the entry keeps an empty text and the report does not fail.
func (c *Client) Timesheet(from, to time.Time, actor string) ([]TimesheetEntry, error) {
	if !to.After(from) {
		return nil, fmt.Errorf("timesheet: window end %s is not after start %s", to.Format(time.RFC3339), from.Format(time.RFC3339))
	}
	project, err := c.requireProject()
	if err != nil {
		return nil, err
	}
	events, err := c.ListEvents(timesheetFilter(from, to, actor, project))
	if err != nil {
		return nil, err
	}
	return c.entriesFromEvents(events), nil
}

// timesheetFilter is shared by Timesheet and TimesheetAll, so both ask for
// the same events.
func timesheetFilter(from, to time.Time, actor, project string) EventFilter {
	return EventFilter{
		Project: project,
		Actor:   actor,
		Kinds:   []EventKind{EventTaskCreated, EventTaskStateChanged, EventTaskCommented},
		// Since is exclusive. Move it back 1ns to include an event at
		// exactly `from`.
		Since: from.Add(-time.Nanosecond),
		Until: to,
	}
}

// entriesFromEvents expects events newest first and returns entries oldest
// first. It reverses events in place.
func (c *Client) entriesFromEvents(events []Event) []TimesheetEntry {
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}

	subjects := map[TaskID]string{}
	comments := map[TaskID][]Comment{}

	out := make([]TimesheetEntry, 0, len(events))
	for _, e := range events {
		entry, ok := c.eventToEntry(e, subjects, comments)
		if !ok {
			continue // non-milestone state transition
		}
		out = append(out, entry)
	}
	return out
}

// eventToEntry returns false when the event is not a milestone, for
// example a change to blocked.
func (c *Client) eventToEntry(e Event, subjects map[TaskID]string, comments map[TaskID][]Comment) (TimesheetEntry, bool) {
	entry := TimesheetEntry{Timestamp: e.Timestamp, TaskID: e.TaskID, Actor: e.Actor}

	switch e.Kind {
	case EventTaskCreated:
		entry.Activity = ActivityCreated
	case EventTaskStateChanged:
		to, _ := e.Payload["to"].(string)
		switch TaskState(to) {
		case TaskStateInProgress:
			entry.Activity = ActivityStarted
		case TaskStateDone, TaskStateCancelled:
			entry.Activity = ActivityFinished
			entry.Detail = to
		default:
			return TimesheetEntry{}, false
		}
	case EventTaskCommented:
		entry.Activity = ActivityCommented
		commentID, _ := e.Payload["comment_id"].(string)
		entry.Detail = c.resolveCommentText(e.TaskID, commentID, comments)
	default:
		return TimesheetEntry{}, false
	}

	entry.TaskSubject = c.resolveSubject(e.TaskID, subjects)
	return entry, true
}

// resolveSubject returns "" when the task cannot be loaded, so the entry
// stays in the timesheet.
func (c *Client) resolveSubject(id TaskID, cache map[TaskID]string) string {
	if subject, seen := cache[id]; seen {
		return subject
	}
	subject := ""
	if t, err := c.GetTask(id); err == nil {
		subject = t.Subject
	}
	cache[id] = subject
	return subject
}

// resolveCommentText returns "" when the task or comment cannot be found.
func (c *Client) resolveCommentText(id TaskID, commentID string, cache map[TaskID][]Comment) string {
	list, seen := cache[id]
	if !seen {
		list, _ = c.GetTaskComments(id) // error: no comments
		cache[id] = list
	}
	for _, cm := range list {
		if cm.ID == commentID {
			return cm.Comment
		}
	}
	return ""
}

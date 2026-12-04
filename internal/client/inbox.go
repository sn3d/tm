package client

import (
	"fmt"
	"log"
	"sort"
	"time"
)

// Inbox shows an actor what needs work now and what changed since LastSeenAt.
//
// There is no "unread" flag. To hand off work, an actor changes the state
// and assigns the task to the next actor. The task then moves to the new
// actor's inbox. Done and cancelled tasks are in no inbox.
type Inbox struct {
	Actor   string
	Project string
	// Tasks are the open and active tasks assigned to the actor.
	Tasks []Task
	// Resumable are the Tasks that changed after LastSeenAt.
	Resumable []Task
	// RecentChanges are events by other actors after LastSeenAt, on Tasks or
	// assigning a task to the actor. Oldest first.
	RecentChanges []Event
	LastSeenAt    time.Time
}

// Inbox returns the actor's inbox and moves their cursor to now, so the next
// call shows only newer events. If the cursor write fails, Inbox only logs it.
func (c *Client) Inbox(actor string) (*Inbox, error) {
	return c.inbox(actor, true)
}

// PeekInbox is Inbox without moving the cursor.
func (c *Client) PeekInbox(actor string) (*Inbox, error) {
	return c.inbox(actor, false)
}

func (c *Client) inbox(actor string, advance bool) (*Inbox, error) {
	project, err := c.requireProject()
	if err != nil {
		return nil, err
	}
	return c.inboxFor(actor, project, advance)
}

func (c *Client) inboxFor(actor, project string, advance bool) (*Inbox, error) {
	if actor == "" {
		return nil, fmt.Errorf("inbox: actor is required")
	}

	cursors := c.backend.ActorCursors()
	lastSeen, err := cursors.Get(actor, project)
	if err != nil {
		return nil, fmt.Errorf("load cursor for %q in %q: %w", actor, project, err)
	}

	tasks, err := c.assignedTasks(actor, project)
	if err != nil {
		return nil, err
	}
	changes, err := c.recentChanges(actor, project, tasks, lastSeen)
	if err != nil {
		return nil, err
	}

	if advance {
		if err := cursors.Set(actor, project, time.Now().UTC()); err != nil {
			log.Printf("inbox cursor advance failed (actor=%s project=%s): %v", actor, project, err)
		}
	}

	return &Inbox{
		Actor:         actor,
		Project:       project,
		Tasks:         tasks,
		Resumable:     resumableTasks(tasks, lastSeen),
		RecentChanges: changes,
		LastSeenAt:    lastSeen,
	}, nil
}

func resumableTasks(tasks []Task, lastSeen time.Time) []Task {
	out := make([]Task, 0, len(tasks))
	for _, t := range tasks {
		if t.UpdatedAt.After(lastSeen) {
			out = append(out, t)
		}
	}
	return out
}

func (c *Client) assignedTasks(actor, project string) ([]Task, error) {
	all, err := c.backend.Tasks().GetAll(project)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	out := make([]Task, 0)
	for _, t := range all {
		if t.AssignedAgent != actor {
			continue
		}
		// Hide archived tasks, even when they are in progress.
		if t.ArchivedAt != nil {
			continue
		}
		switch t.State.Category() {
		case CategoryOpen, CategoryActive:
			out = append(out, t)
		}
	}
	sortTasksByRecency(out)
	return out, nil
}

// sortTasksByRecency sorts newest first. The ref breaks ties, so the order
// is stable across projects too.
func sortTasksByRecency(tasks []Task) {
	sort.SliceStable(tasks, func(i, j int) bool {
		if !tasks[i].UpdatedAt.Equal(tasks[j].UpdatedAt) {
			return tasks[i].UpdatedAt.After(tasks[j].UpdatedAt)
		}
		return tasks[i].ID.String() < tasks[j].ID.String()
	})
}

// recentChanges skips the actor's own events, because they are not news.
func (c *Client) recentChanges(actor, project string, tasks []Task, since time.Time) ([]Event, error) {
	events, err := c.backend.Events().List(EventFilter{Project: project, Since: since})
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}

	taskIDs := make(map[TaskID]struct{}, len(tasks))
	for _, t := range tasks {
		taskIDs[t.ID] = struct{}{}
	}

	out := make([]Event, 0, len(events))
	for _, e := range events {
		if e.Actor == actor {
			continue
		}
		if c.eventInvolvesActor(e, actor, taskIDs) {
			out = append(out, e)
		}
	}
	sortEventsChronologically(out)
	return out, nil
}

func sortEventsChronologically(events []Event) {
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].Timestamp.Equal(events[j].Timestamp) {
			return events[i].ID < events[j].ID
		}
		return events[i].Timestamp.Before(events[j].Timestamp)
	})
}

func (c *Client) eventInvolvesActor(e Event, actor string, taskIDs map[TaskID]struct{}) bool {
	if !e.TaskID.IsZero() {
		if _, ok := taskIDs[e.TaskID]; ok {
			return true
		}
	}
	if e.Kind == EventTaskAssigned {
		if to, _ := e.Payload["to"].(string); to == actor {
			return true
		}
	}
	return false
}

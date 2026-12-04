package client

import (
	"fmt"
	"time"
)

// InboxAll returns one inbox for each non-archived project, in ticker order.
// It skips projects where the actor has nothing to do. It advances the cursor
// of each project.
//
// It reads only the current instance, so instances (for example work and
// personal) stay isolated.
func (c *Client) InboxAll(actor string) ([]*Inbox, error) {
	if actor == "" {
		return nil, fmt.Errorf("inbox: actor is required")
	}
	projects, err := c.backend.Projects().GetAll(false)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	out := make([]*Inbox, 0, len(projects))
	for _, p := range projects {
		box, err := c.inboxFor(actor, p.Ticker, true)
		if err != nil {
			return nil, fmt.Errorf("inbox for project %s: %w", p.Ticker, err)
		}
		if len(box.Tasks) == 0 && len(box.RecentChanges) == 0 {
			continue
		}
		out = append(out, box)
	}
	return out, nil
}

// PeekInboxAll is InboxAll without advancing any cursor.
func (c *Client) PeekInboxAll(actor string) ([]*Inbox, error) {
	if actor == "" {
		return nil, fmt.Errorf("inbox: actor is required")
	}
	projects, err := c.backend.Projects().GetAll(false)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	out := make([]*Inbox, 0, len(projects))
	for _, p := range projects {
		box, err := c.inboxFor(actor, p.Ticker, false)
		if err != nil {
			return nil, fmt.Errorf("inbox for project %s: %w", p.Ticker, err)
		}
		if len(box.Tasks) == 0 && len(box.RecentChanges) == 0 {
			continue
		}
		out = append(out, box)
	}
	return out, nil
}

// JournalAll returns events from all projects in the instance, newest first.
// If filter.Project is set, it returns only that project.
func (c *Client) JournalAll(filter EventFilter) ([]Event, error) {
	events, err := c.backend.Events().List(filter)
	if err != nil {
		return nil, fmt.Errorf("list events across projects: %w", err)
	}
	return events, nil
}

// TimesheetAll is Timesheet for all projects in the instance.
func (c *Client) TimesheetAll(from, to time.Time, actor string) ([]TimesheetEntry, error) {
	if !to.After(from) {
		return nil, fmt.Errorf("timesheet: window end %s is not after start %s",
			to.Format(time.RFC3339), from.Format(time.RFC3339))
	}
	events, err := c.JournalAll(timesheetFilter(from, to, actor, ""))
	if err != nil {
		return nil, err
	}
	return c.entriesFromEvents(events), nil
}

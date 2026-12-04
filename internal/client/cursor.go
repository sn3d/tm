package client

import "time"

// ActorCursorRepository stores the "last seen" time of an actor in a project.
// Client.Inbox uses it to find recent changes.
//
// The cursor is per project. A global cursor would mark all projects as seen
// when the actor looks at only one.
type ActorCursorRepository interface {
	// Get returns the zero time when the actor never looked at the project,
	// so all events are new.
	Get(actor, project string) (time.Time, error)
	Set(actor, project string, ts time.Time) error
}

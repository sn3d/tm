package client

// Backend is a persistence implementation that gives one repository per entity.
// One Backend is one database instance with many projects, so cross-project
// reads (InboxAll, JournalAll) use one connection.
type Backend interface {
	Projects() ProjectsRepository
	Tasks() TasksRepository
	Descriptions() DescriptionsRepository
	Comments() CommentsRepository
	Events() EventsRepository
	ActorCursors() ActorCursorRepository
}

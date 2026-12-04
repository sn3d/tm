package client

import "time"

// CommentID is a ULID. It is unique across projects, so it has no project part.
type CommentID = string

type Comment struct {
	ID      CommentID
	Who     string
	Comment string
	// CreatedAt is stored, not read from the ULID. Rows merged from several
	// databases (`tm migrate`) have no useful ULID order.
	CreatedAt time.Time
}

type CommentsRepository interface {
	// Add inserts a comment on the task. It sets c.ID, and sets c.CreatedAt
	// when it is zero.
	Add(ref TaskID, c *Comment) (err error)
	// GetForTask returns every comment on the task, oldest first.
	GetForTask(ref TaskID) (comments []Comment, err error)
}

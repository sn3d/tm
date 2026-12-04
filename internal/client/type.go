package client

// Category groups states by meaning. State names are labels for users; code
// uses the category, for example to filter open work or check dependencies.
type Category int

const (
	CategoryOpen      Category = iota // not started yet
	CategoryActive                    // in flight
	CategoryDone                      // finished successfully
	CategoryCancelled                 // finished without completion
)

package tui

import (
	"sync"

	"github.com/fatih/color"
	"github.com/sn3d/tm/internal/client"
)

// defaultResolver serves callers without user styling. It is built lazily
// so that import does not allocate the default maps.
var (
	defaultResolverOnce sync.Once
	defaultResolver     *Resolver
)

// TaskStateBadge renders a state badge with the built-in styling only.
// Use it when no *client.Config is available.
func TaskStateBadge(s client.TaskState) string {
	defaultResolverOnce.Do(func() { defaultResolver = NewResolver(client.Styling{}) })
	return defaultResolver.StateBadge(s)
}

// Dash returns a dim em-dash when s is empty, otherwise s.
func Dash(s string) string {
	if s == "" {
		return color.HiBlackString("—")
	}
	return s
}

// RefText renders a task reference as "#42", or as "TM/#42" when qualified
// is true. Cross-project views need the qualified form to show the project.
// The zero ref renders as a dim em-dash.
func RefText(ref client.TaskID, displayName string, qualified bool) string {
	if ref.IsZero() {
		return color.HiBlackString("—")
	}
	if qualified {
		return ref.Display(displayName)
	}
	return "#" + ref.ID
}

// RefBare renders the "#42" form. The zero ref renders as "".
func RefBare(ref client.TaskID) string {
	if ref.IsZero() {
		return ""
	}
	return "#" + ref.ID
}

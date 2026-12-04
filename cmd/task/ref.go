package task

import (
	"github.com/sn3d/tm/internal/client"
)

// displayRef renders a qualified ref in the project's display casing, e.g.
// `TM/#42`. It never returns a bare `42`: an agent could use that in another
// project and change the wrong task.
func displayRef(c *client.Client, ref client.TaskID) string {
	if ref.IsZero() {
		return ""
	}
	return ref.Display(projectDisplayName(c, ref.Project))
}

// projectDisplayName returns the display casing of ticker, or "" if the
// project does not load. Display then uses the canonical form.
func projectDisplayName(c *client.Client, ticker string) string {
	if c == nil || ticker == "" {
		return ""
	}
	p, err := c.Projects().GetByTicker(ticker)
	if err != nil || p == nil {
		return ""
	}
	return p.DisplayName
}

// Package board is the BubbleTea model for `tm board`: a kanban view with
// four columns (Backlog, In Progress, Review, Done) and a task detail view.
// The 7 task states share 4 columns, because 7 columns are too narrow on a
// normal terminal. The caller gives the data access as functions.
package board

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/sn3d/tm/internal/client"
	"github.com/sn3d/tm/internal/tui"
)

// Column groups task states into one visual lane.
type Column struct {
	Title  string
	Header client.TaskState // main state; cards in it show no state badge
	States []client.TaskState
}

// columns lists the lanes from left to right. A move to a column sets its
// Header state.
var columns = []Column{
	{Title: "Backlog", Header: client.TaskStateTodo,
		States: []client.TaskState{client.TaskStateDraft, client.TaskStateTodo}},
	{Title: "In Progress", Header: client.TaskStateInProgress,
		States: []client.TaskState{client.TaskStateInProgress, client.TaskStateBlocked}},
	{Title: "Review", Header: client.TaskStateInReview,
		States: []client.TaskState{client.TaskStateInReview}},
	{Title: "Done", Header: client.TaskStateDone,
		States: []client.TaskState{client.TaskStateDone, client.TaskStateCancelled}},
}

// cardSlotLines is the height of one card: at most 3 lines plus 1 blank
// separator. All cards count as this height, so the number of visible cards
// does not depend on which cards have a labels row.
const cardSlotLines = 4

// columnHeaderLines is the "Title (n)" header plus a blank line.
const columnHeaderLines = 2

// visibleCardCapacity returns how many cards fit in one column for the
// terminal height. It must reserve every row drawn around the cards.
// If not, the bottom border and the footer go off the screen.
// It returns at least 1, so a small terminal still shows the selected card.
func visibleCardCapacity(height int) int {
	const (
		borderRows    = 2 // ╭ top + ╰ bottom
		hintRows      = 3 // top hint (1) + bottom hint (blank + line = 2)
		footerReserve = 2 // hint line + status line; a very narrow terminal can clip one card
	)
	avail := height - borderRows - columnHeaderLines - hintRows - footerReserve
	// C cards use 4C-1 rows, because the first card has no separator.
	capacity := (avail + 1) / cardSlotLines
	if capacity < 1 {
		return 1
	}
	return capacity
}

// render draws the kanban board. Each column shows a window of cards that
// starts at scrollOff[i]. A task with a state that no column has is not shown.
func render(tasks []client.Task, resolver *tui.Resolver, totalWidth, totalHeight int, selectedID client.TaskID, scrollOff []int) string {
	colW := columnWidth(totalWidth)
	capacity := visibleCardCapacity(totalHeight)
	grouped := groupByColumn(tasks)
	bodies := make([]string, len(columns))
	maxLines := 0
	for i, col := range columns {
		off := 0
		if i < len(scrollOff) {
			off = scrollOff[i]
		}
		bodies[i] = columnBody(col, grouped[i], resolver, colW, selectedID, off, capacity)
		if n := strings.Count(bodies[i], "\n") + 1; n > maxLines {
			maxLines = n
		}
	}
	// The target is the height of a full column, so the board height stays
	// the same while the user scrolls. The footer then does not move.
	target := max(columnHeaderLines+1+(cardSlotLines*capacity-1)+2, maxLines)
	// Pad before the border is drawn. JoinHorizontal does not make the
	// column heights equal.
	rendered := make([]string, len(columns))
	for i, body := range bodies {
		padded := padLines(body, target)
		rendered[i] = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("8")).
			Padding(0, 1).
			Width(colW).
			Render(padded)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, rendered...)
}

// padLines appends empty lines until body has target lines. It never
// truncates.
func padLines(body string, target int) string {
	have := strings.Count(body, "\n") + 1
	if have >= target {
		return body
	}
	return body + strings.Repeat("\n", target-have)
}

// columnWidth returns the content width of one column. Lipgloss adds the
// border and padding on top of Style.Width, so we subtract them here.
// If not, the rightmost column goes off the screen.
func columnWidth(totalWidth int) int {
	const (
		columnFrameOverhead = 4 // 2 border cells + 2 padding cells
		minColumnWidth      = 24
		defaultWidth        = 28
	)
	if totalWidth <= 0 {
		return defaultWidth
	}
	per := totalWidth/len(columns) - columnFrameOverhead
	if per < minColumnWidth {
		return minColumnWidth
	}
	return per
}

// groupByColumn puts tasks into columns. Each column shows the oldest task
// first, so the card that waits longest is at the top.
func groupByColumn(tasks []client.Task) [][]client.Task {
	state2col := make(map[client.TaskState]int, 8)
	for i, col := range columns {
		for _, s := range col.States {
			state2col[s] = i
		}
	}
	buckets := make([][]client.Task, len(columns))
	for _, t := range tasks {
		idx, ok := state2col[t.State]
		if !ok {
			continue
		}
		buckets[idx] = append(buckets[idx], t)
	}
	for i := range buckets {
		sort.SliceStable(buckets[i], func(a, b int) bool {
			return buckets[i][a].CreatedAt.Before(buckets[i][b].CreatedAt)
		})
	}
	return buckets
}

var (
	idStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
	dimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	// selectionStyle uses bright yellow, which is easy to see on light and
	// dark themes and is not a label color.
	selectionStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("11"))
)

// selectionMarker marks the focused card. Other cards get spaces of the same
// width, so all cards align.
const (
	selectionMarker = "→"
	markerGutter    = "  " // 2 cells: marker + 1 space
)

// columnBody draws the inside of one column: the header, then at most
// capacity cards from off. "↑ N more" and "↓ N more" show the hidden cards.
// The caller draws the border.
func columnBody(col Column, tasks []client.Task, resolver *tui.Resolver, width int, selectedID client.TaskID, off, capacity int) string {
	header := titleStyle.Render(col.Title) + " " + dimStyle.Render(fmt.Sprintf("(%d)", len(tasks)))
	lines := []string{header, ""}

	// After a resize or a reload, off can be past the end. Clamp it to the
	// last full window, as syncScroll does, so the column is never empty.
	maxOff := max(len(tasks)-capacity, 0)
	start := min(max(off, 0), maxOff)
	end := min(start+capacity, len(tasks))

	// Always reserve the hint rows, also when no card is hidden. If not, the
	// column height changes during scroll and the footer jumps.
	if start > 0 {
		lines = append(lines, dimStyle.Render(fmt.Sprintf("  ↑ %d more", start)))
	} else {
		lines = append(lines, "")
	}
	for i := start; i < end; i++ {
		if i > start {
			lines = append(lines, "")
		}
		t := tasks[i]
		selected := !selectedID.IsZero() && t.ID == selectedID
		// Leave space for the marker, so it does not push out the border.
		card := renderCard(t, col.Header, resolver, width-4-len(markerGutter), selected)
		card = applyMarker(card, selected)
		lines = append(lines, card)
	}
	if end < len(tasks) {
		lines = append(lines, "", dimStyle.Render(fmt.Sprintf("  ↓ %d more", len(tasks)-end)))
	} else {
		lines = append(lines, "", "")
	}
	return strings.Join(lines, "\n")
}

// applyMarker puts the selection marker, or spaces, before the first line
// of card. The other lines get spaces of the same width.
func applyMarker(card string, selected bool) string {
	prefix := strings.Repeat(" ", lipgloss.Width(selectionMarker)) + " "
	if selected {
		prefix = selectionStyle.Render(selectionMarker) + " "
	}
	lines := strings.Split(card, "\n")
	for i, line := range lines {
		if i == 0 {
			lines[i] = prefix + line
		} else {
			lines[i] = strings.Repeat(" ", lipgloss.Width(selectionMarker)+1) + line
		}
	}
	return strings.Join(lines, "\n")
}

// renderCard draws one task:
//
//	#ID  subject
//	    @agent  #parent   (— when no agent; no parent part when no parent)
//	    labels  state     (only when there are labels or a non-header state)
func renderCard(t client.Task, columnHeader client.TaskState, resolver *tui.Resolver, contentWidth int, selected bool) string {
	idText := tui.RefBare(t.ID)
	subjectRoom := contentWidth - lipgloss.Width(idText) - 2
	if subjectRoom < 1 {
		subjectRoom = 1
	}
	idCellStyle := idStyle
	if selected {
		idCellStyle = selectionStyle
	}
	idLine := idCellStyle.Render(idText) + "  " + truncate(t.Subject, subjectRoom)

	var agentLine string
	if t.AssignedAgent != "" {
		agentLine = dimStyle.Render("    @") +
			lipgloss.NewStyle().MaxWidth(contentWidth-5).Render(dimStyle.Render(t.AssignedAgent))
	} else {
		agentLine = dimStyle.Render("    —")
	}
	if !t.ParentID.IsZero() {
		agentLine += dimStyle.Render("  ") + dimStyle.Render(tui.RefBare(t.ParentID))
	}

	parts := []string{idLine, agentLine}
	var bottom []string
	// Use no icons. Some terminals draw emoji with an unexpected width,
	// which breaks the column grid.
	if len(t.Labels) > 0 {
		bottom = append(bottom, resolver.LabelsText(t.Labels))
	}
	if t.State != "" && t.State != columnHeader {
		bottom = append(bottom, resolver.StateText(t.State))
	}
	if len(bottom) > 0 {
		joined := strings.Join(bottom, "  ")
		clipped := lipgloss.NewStyle().MaxWidth(contentWidth - 4).Render(joined)
		parts = append(parts, "    "+clipped)
	}
	return strings.Join(parts, "\n")
}

// truncate clips s to max display cells and ends it with "…". It counts
// emoji as two cells. If max is 1 or less, it returns s unchanged. If max is
// 2 or 3, it cuts s to max runes without "…".
func truncate(s string, max int) string {
	if max <= 1 {
		return s
	}
	if lipgloss.Width(s) <= max {
		return s
	}
	r := []rune(s)
	if max <= 3 {
		return string(r[:min(max, len(r))])
	}
	for cut := len(r); cut > 0; cut-- {
		candidate := string(r[:cut]) + "…"
		if lipgloss.Width(candidate) <= max {
			return candidate
		}
	}
	return "…"
}

package board

import (
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/lipgloss"
)

// newCommentTextarea returns a new focused textarea for the comment modal.
func newCommentTextarea(width int) textarea.Model {
	ta := textarea.New()
	ta.Placeholder = "Type your comment. Markdown is supported."
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetWidth(width)
	ta.SetHeight(6)
	ta.Focus()
	return ta
}

// commentTextareaWidth returns the textarea width, from 40 to 100 columns.
func commentTextareaWidth(termWidth int) int {
	w := termWidth - 8
	if w < 40 {
		w = 40
	}
	if w > 100 {
		w = 100
	}
	return w
}

// renderCommentModal draws the textarea in a panel with a title and a hint.
func renderCommentModal(area string) string {
	title := titleStyle.Render("Add comment")
	hint := dimStyle.Render("ctrl+s submit  ·  esc cancel")
	body := title + "\n\n" + area + "\n\n" + hint
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("8")).
		Padding(1, 2).
		Render(body)
}

package tui

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// ColIDWidth fits "TICKER/#id" with a ticker of up to 15 characters.
	// PadRight does not truncate, so a narrow column pushes into the next one.
	ColIDWidth      = 22
	ColSubjectWidth = 62
	ColStateWidth   = 16
	ColAgentWidth   = 18
	ColLabelsWidth  = 30
	ColParentWidth  = 14
)

var (
	ansiRE  = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	emojiRE = regexp.MustCompile(`[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}]`)
)

// PadRight pads s with spaces to width visible cells, as VisualWidth counts
// them. It never truncates s.
func PadRight(s string, width int) string {
	used := VisualWidth(s)
	if used >= width {
		return s
	}
	return s + strings.Repeat(" ", width-used)
}

// VisualWidth returns the terminal column count of s. ANSI color codes count
// zero, badge emojis count two, and other runes count one. It is not a full
// Unicode width calculator.
func VisualWidth(s string) int {
	stripped := ansiRE.ReplaceAllString(s, "")
	emojiCount := len(emojiRE.FindAllString(stripped, -1))
	withoutEmoji := emojiRE.ReplaceAllString(stripped, "")
	return utf8.RuneCountInString(withoutEmoji) + emojiCount*2
}

// Truncate clips s to max runes, with "..." as the last three. max must be
// at least 3.
func Truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-3]) + "..."
}

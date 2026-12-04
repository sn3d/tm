// Package tui holds shared terminal rendering helpers: state and label
// badges, table padding, and markdown output.
package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/fatih/color"
	"github.com/sn3d/tm/internal/client"
)

// DefaultStyling returns the built-in palette. `tm init` also writes it to
// the config file, so the file shows the same defaults that the binary uses.
func DefaultStyling() client.Styling {
	return client.Styling{
		States: map[string]client.Style{
			string(client.TaskStateDraft):      {Icon: "📝", Color: "yellow"},
			string(client.TaskStateTodo):       {Icon: "📋", Color: "yellow"},
			string(client.TaskStateInProgress): {Icon: "🔄", Color: "cyan"},
			string(client.TaskStateBlocked):    {Icon: "⛔", Color: "red"},
			string(client.TaskStateInReview):   {Icon: "👀", Color: "magenta"},
			string(client.TaskStateDone):       {Icon: "✅", Color: "green"},
			string(client.TaskStateCancelled):  {Icon: "🚫", Color: "gray"},
		},
		Labels: map[string]client.Style{
			"plan": {Icon: "📝", Color: "magenta"},
			"bug":  {Color: "red"},
			"task": {Color: "white"},
		},
		LabelsDefault: client.Style{Color: "white"},
	}
}

// Resolver renders state and label badges with user styling on top of
// DefaultStyling. It does not change after NewResolver, so it is safe to reuse.
type Resolver struct {
	states        map[string]client.Style
	labels        map[string]client.Style
	labelsDefault client.Style
	unknownState  client.Style // for state names not in states
}

// NewResolver puts user on top of DefaultStyling. A non-empty field in user
// wins over the default field. A zero user gives the built-in palette.
func NewResolver(user client.Styling) *Resolver {
	def := DefaultStyling()
	merged := overlay(def, user)
	return &Resolver{
		states:        merged.States,
		labels:        merged.Labels,
		labelsDefault: nonEmpty(merged.LabelsDefault, def.LabelsDefault),
		unknownState:  client.Style{Icon: "❓", Color: "gray"},
	}
}

// overlay copies the rules of client.mergeStyling. The client merge does not
// know the built-in defaults, so the default fallback stays in this package.
func overlay(def, user client.Styling) client.Styling {
	out := client.Styling{
		States:        copyStyleMap(def.States),
		Labels:        copyStyleMap(def.Labels),
		LabelsDefault: def.LabelsDefault,
	}
	for k, v := range user.States {
		out.States[k] = mergeOver(out.States[k], v)
	}
	for k, v := range user.Labels {
		if out.Labels == nil {
			out.Labels = map[string]client.Style{}
		}
		out.Labels[k] = mergeOver(out.Labels[k], v)
	}
	out.LabelsDefault = mergeOver(out.LabelsDefault, user.LabelsDefault)
	return out
}

func copyStyleMap(in map[string]client.Style) map[string]client.Style {
	if len(in) == 0 {
		return map[string]client.Style{}
	}
	out := make(map[string]client.Style, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func mergeOver(base, over client.Style) client.Style {
	if over.Icon != "" {
		base.Icon = over.Icon
	}
	if over.Color != "" {
		base.Color = over.Color
	}
	return base
}

// nonEmpty returns a if any field is set, else b.
func nonEmpty(a, b client.Style) client.Style {
	if a.Icon != "" || a.Color != "" {
		return a
	}
	return b
}

// StateBadge renders "<icon> <state>" in the state color. An unknown state
// gets a gray "❓ <state>" badge.
func (r *Resolver) StateBadge(s client.TaskState) string {
	st, ok := r.states[string(s)]
	if !ok {
		st = r.unknownState
	}
	return applyColor(st.Color, st.Icon+" "+string(s))
}

// LabelBadge renders "<icon> <name>" for one label. A label without its own
// style uses LabelsDefault.
func (r *Resolver) LabelBadge(name string) string {
	st, ok := r.labels[name]
	if !ok {
		st = r.labelsDefault
	}
	text := name
	if st.Icon != "" {
		text = st.Icon + " " + name
	}
	return applyColor(st.Color, text)
}

// StateText renders the colored state name without the icon. Use it in
// fixed-width grids: some terminals draw emoji with an unexpected width.
func (r *Resolver) StateText(s client.TaskState) string {
	st, ok := r.states[string(s)]
	if !ok {
		st = r.unknownState
	}
	return applyColor(st.Color, string(s))
}

// LabelText renders the colored label name without the icon, like StateText.
func (r *Resolver) LabelText(name string) string {
	st, ok := r.labels[name]
	if !ok {
		st = r.labelsDefault
	}
	return applyColor(st.Color, name)
}

// LabelsText joins LabelText values with ", ". No labels give a dim em-dash.
func (r *Resolver) LabelsText(names []string) string {
	if len(names) == 0 {
		return Dash("")
	}
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = r.LabelText(n)
	}
	return strings.Join(parts, ", ")
}

// LabelsBadge joins LabelBadge values with ", ". No labels give a dim em-dash.
func (r *Resolver) LabelsBadge(names []string) string {
	if len(names) == 0 {
		return Dash("")
	}
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = r.LabelBadge(n)
	}
	return strings.Join(parts, ", ")
}

// applyColor colors text by a color name or a "#rrggbb" hex value. Hex goes
// through lipgloss, which picks the nearest color on terminals without
// truecolor. An empty or unknown name returns text unchanged.
func applyColor(name, text string) string {
	if text == "" {
		return ""
	}
	if name == "" {
		return text
	}
	if strings.HasPrefix(name, "#") {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(name)).Render(text)
	}
	switch strings.ToLower(name) {
	case "red":
		return color.RedString("%s", text)
	case "green":
		return color.GreenString("%s", text)
	case "yellow":
		return color.YellowString("%s", text)
	case "blue":
		return color.BlueString("%s", text)
	case "cyan":
		return color.CyanString("%s", text)
	case "magenta":
		return color.MagentaString("%s", text)
	case "white":
		return color.WhiteString("%s", text)
	case "gray", "grey":
		return color.HiBlackString("%s", text)
	case "bright_red":
		return color.HiRedString("%s", text)
	case "bright_green":
		return color.HiGreenString("%s", text)
	case "bright_yellow":
		return color.HiYellowString("%s", text)
	case "bright_blue":
		return color.HiBlueString("%s", text)
	case "bright_cyan":
		return color.HiCyanString("%s", text)
	case "bright_magenta":
		return color.HiMagentaString("%s", text)
	case "bright_white":
		return color.HiWhiteString("%s", text)
	}
	// A typo in a color name must not hide the badge.
	return text
}

package client

// Styling holds the icons and colors that users can override in the TUI.
// Keys that are not set use the built-in defaults.
type Styling struct {
	// States is keyed by state name ("todo", "in_progress", ...).
	States map[string]Style `yaml:"states,omitempty"`

	// Labels is keyed by label ("plan", "bug", ...). Other labels use
	// LabelsDefault.
	Labels map[string]Style `yaml:"labels,omitempty"`

	LabelsDefault Style `yaml:"labels_default,omitempty"`
}

// Style is the icon and color of one badge. An empty field uses the value
// from the next config layer, or the built-in default. Color is a name
// ("red", "bright_red") or hex ("#ff5577").
type Style struct {
	Icon  string `yaml:"icon,omitempty"`
	Color string `yaml:"color,omitempty"`
}

// mergeStyling puts project on top of global. For each key, the non-empty
// Style fields of project win.
func mergeStyling(global, project Styling) Styling {
	out := Styling{
		States:        copyStyleMap(global.States),
		Labels:        copyStyleMap(global.Labels),
		LabelsDefault: global.LabelsDefault,
	}
	for k, v := range project.States {
		if out.States == nil {
			out.States = map[string]Style{}
		}
		out.States[k] = mergeStyle(out.States[k], v)
	}
	for k, v := range project.Labels {
		if out.Labels == nil {
			out.Labels = map[string]Style{}
		}
		out.Labels[k] = mergeStyle(out.Labels[k], v)
	}
	out.LabelsDefault = mergeStyle(out.LabelsDefault, project.LabelsDefault)
	return out
}

func mergeStyle(base, over Style) Style {
	if over.Icon != "" {
		base.Icon = over.Icon
	}
	if over.Color != "" {
		base.Color = over.Color
	}
	return base
}

func copyStyleMap(in map[string]Style) map[string]Style {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]Style, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

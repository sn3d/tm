package client

import (
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// TaskRef identifies a task in any project, written as `TICKER/#id`
// (for example `TM/#42`). The zero value means "no task".
type TaskRef struct {
	Project string // canonical lowercase ticker
	ID      string // digits only, e.g. "42"
}

// TaskID is another name for TaskRef.
type TaskID = TaskRef

// NewTaskRef canonicalises the ticker. It returns an error when the ticker is
// not valid.
func NewTaskRef(project, id string) (TaskRef, error) {
	canon, err := CanonicalTicker(project)
	if err != nil {
		return TaskRef{}, err
	}
	return TaskRef{Project: canon, ID: id}, nil
}

// MustTaskRef is like NewTaskRef but panics on an invalid ticker.
func MustTaskRef(project, id string) TaskRef {
	ref, err := NewTaskRef(project, id)
	if err != nil {
		panic(err)
	}
	return ref
}

// IsZero reports whether both Project and ID are empty. A ref with only a
// Project is not zero.
func (r TaskRef) IsZero() bool {
	return r.Project == "" && r.ID == ""
}

// String returns the canonical form `tm/#42`, which TM stores and sends.
// The zero ref gives "".
func (r TaskRef) String() string {
	if r.IsZero() {
		return ""
	}
	if r.Project == "" {
		// Show "#42", not "/#42".
		return "#" + r.ID
	}
	return r.Project + "/#" + r.ID
}

// Display returns the ref with the project's DisplayName, such as `TM/#42`.
// An empty displayName gives String().
func (r TaskRef) Display(displayName string) string {
	if r.IsZero() {
		return ""
	}
	if displayName == "" {
		return r.String()
	}
	return displayName + "/#" + r.ID
}

// ParseTaskRef parses these forms:
//
//	tm/#42  -> {tm, 42}
//	TM/#42  -> {tm, 42}   (ticker canonicalised)
//	tm/42   -> {tm, 42}   ('#' is optional on input)
//	42      -> {<defaultProject>, 42}
//	#42     -> {<defaultProject>, 42}
//
// A bare ID with no defaultProject is an error, so TM never guesses a
// project. An empty string gives the zero ref and no error.
func ParseTaskRef(s string, defaultProject string) (TaskRef, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return TaskRef{}, nil
	}

	project, idPart := defaultProject, trimmed
	if slash := strings.LastIndex(trimmed, "/"); slash >= 0 {
		project, idPart = trimmed[:slash], trimmed[slash+1:]
		if project == "" {
			return TaskRef{}, fmt.Errorf("invalid task reference %q: missing project ticker before '/'", s)
		}
	}

	idPart = strings.TrimPrefix(idPart, "#")
	if err := validateBareID(idPart, s); err != nil {
		return TaskRef{}, err
	}

	if project == "" {
		return TaskRef{}, fmt.Errorf("task reference %q has no project and no project is mapped for the current directory; "+
			"pass TICKER/#%s or --project TICKER", s, idPart)
	}
	canon, err := CanonicalTicker(project)
	if err != nil {
		return TaskRef{}, fmt.Errorf("invalid task reference %q: %w", s, err)
	}
	return TaskRef{Project: canon, ID: idPart}, nil
}

// validateBareID allows only digits, so a typo like "tm/#4b" fails here and
// not as a silent "not found".
func validateBareID(id, original string) error {
	if id == "" {
		return fmt.Errorf("invalid task reference %q: missing task ID", original)
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return fmt.Errorf("invalid task reference %q: task ID %q must be numeric", original, id)
		}
	}
	return nil
}

// MarshalJSON encodes a TaskRef as a string, not an object. MCP clients and
// stored event payloads expect a string.
func (r TaskRef) MarshalJSON() ([]byte, error) {
	return json.Marshal(r.String())
}

// UnmarshalJSON requires a project in the ref. A bare "42" is an error.
func (r *TaskRef) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("task reference must be a string: %w", err)
	}
	ref, err := ParseTaskRef(s, "")
	if err != nil {
		return err
	}
	*r = ref
	return nil
}

// MarshalYAML encodes a TaskRef as a string, like MarshalJSON.
func (r TaskRef) MarshalYAML() (any, error) {
	return r.String(), nil
}

// UnmarshalYAML requires a project in the ref, like UnmarshalJSON.
func (r *TaskRef) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return fmt.Errorf("task reference must be a string: %w", err)
	}
	ref, err := ParseTaskRef(s, "")
	if err != nil {
		return err
	}
	*r = ref
	return nil
}

// ParseTaskRefs parses each ref with ParseTaskRef. It skips empty entries,
// returns nil when no ref is left, and stops at the first error.
func ParseTaskRefs(in []string, defaultProject string) ([]TaskRef, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]TaskRef, 0, len(in))
	for _, s := range in {
		ref, err := ParseTaskRef(s, defaultProject)
		if err != nil {
			return nil, err
		}
		if ref.IsZero() {
			continue
		}
		out = append(out, ref)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// FormatTaskRefs returns the String form of each ref, or nil for no refs.
func FormatTaskRefs(refs []TaskRef) []string {
	if len(refs) == 0 {
		return nil
	}
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.String()
	}
	return out
}

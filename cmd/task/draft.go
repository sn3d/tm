package task

import (
	"fmt"

	"github.com/sn3d/tm/internal/client"
	"github.com/sn3d/tm/internal/editor"
)

// DraftFromTask fills the editor template from an existing task.
// `tm edit` and the `tm board` detail view share it, so both show the
// same fields.
func DraftFromTask(t *client.Task) editor.TaskDraft {
	return editor.TaskDraft{
		Subject:     t.Subject,
		Description: t.Description,
		Assigned:    t.AssignedAgent,
		State:       t.State.String(),
		DependsOn:   client.FormatTaskRefs(t.DependsOn),
		Parent:      t.ParentID.String(),
		Labels:      t.Labels,
		Mode:        string(t.Mode),
	}
}

// EditInputFromDraft turns a saved draft into input for Client.EditTask.
// It does not save anything. It returns an error if the subject is empty or
// if a task reference, state or mode is not valid. References resolve in
// the current project. An empty state keeps the state of current.
func EditInputFromDraft(c *client.Client, current *client.Task, draft editor.TaskDraft) (client.EditTaskInput, error) {
	if draft.Subject == "" {
		return client.EditTaskInput{}, fmt.Errorf("aborting: subject is empty")
	}
	dependsOn, err := c.ParseRefs(draft.DependsOn)
	if err != nil {
		return client.EditTaskInput{}, err
	}
	parentID, err := c.ParseRef(draft.Parent)
	if err != nil {
		return client.EditTaskInput{}, err
	}
	state := current.State
	if draft.State != "" {
		if state, err = client.ParseTaskState(draft.State); err != nil {
			return client.EditTaskInput{}, err
		}
	}
	mode, err := client.ParseTaskMode(draft.Mode)
	if err != nil {
		return client.EditTaskInput{}, err
	}
	return client.EditTaskInput{
		Subject:       draft.Subject,
		Description:   draft.Description,
		State:         state,
		AssignedAgent: draft.Assigned,
		DependsOn:     dependsOn,
		ParentID:      parentID,
		Labels:        draft.Labels,
		Mode:          mode,
	}, nil
}

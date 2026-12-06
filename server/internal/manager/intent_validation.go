package manager

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// intentRequirement is what a non-task intent kind needs: the check on the
// intent, and the error to give when it fails.
type intentRequirement struct {
	met     func(Intent) bool
	message string
}

var intentRequirements = map[string]intentRequirement{
	KindStatusChange:   {func(i Intent) bool { return i.Ref != "" && i.Status != "" }, "status_change requires ref and status"},
	KindComment:        {func(i Intent) bool { return i.Ref != "" && strings.TrimSpace(i.Comment) != "" }, "comment requires ref and comment"},
	KindBoardCommand:   {func(i Intent) bool { return i.BoardAction != "" }, "board_command requires board_action"},
	KindAssigneeChange: {func(i Intent) bool { return i.Ref != "" && i.Assignee != "" }, "assignee_change requires ref and assignee"},
	KindPriorityChange: {func(i Intent) bool { return i.Ref != "" && i.Priority != nil }, "priority_change requires ref and priority"},
	KindCancel:         {func(i Intent) bool { return i.Ref != "" }, "cancel requires ref"},
	KindQuestion:       {func(i Intent) bool { return i.Ref != "" || strings.TrimSpace(i.Query) != "" }, "question requires ref or query"},
}

// ValidateIntent checks required fields for a structured intent.
func ValidateIntent(intent Intent) error {
	if intent.Kind == KindTask {
		return validateTaskIntent(intent)
	}
	need, ok := intentRequirements[intent.Kind]
	if !ok {
		return fmt.Errorf("unknown kind %q", intent.Kind)
	}
	if !need.met(intent) {
		return errors.New(need.message)
	}
	return nil
}

func validateTaskIntent(intent Intent) error {
	if strings.TrimSpace(intent.Project) == "" {
		return fmt.Errorf("task intent requires project")
	}
	if strings.TrimSpace(intent.Title) == "" {
		return fmt.Errorf("task intent requires title")
	}
	if strings.TrimSpace(intent.Description) == "" {
		return fmt.Errorf("task intent requires description")
	}
	return nil
}

// SchemaObject returns the intent schema as parsed JSON for HTTP responses.
func SchemaObject() (any, error) {
	var raw any
	if err := json.Unmarshal([]byte(IntentJSONSchema), &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

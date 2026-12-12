package democheck

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Find explicit typed edits in the action fixtures. A list without an element
// and an omitted object property cannot exercise a newly registered member.
func collectMemberPaths(value any, path string, found map[string]bool) {
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			collectMemberPaths(item, path+"[]", found)
		}
	case map[string]any:
		for name, member := range value {
			child := path + "." + name
			found[child] = true
			collectMemberPaths(member, child, found)
		}
	}
}

// nestedActionIDs maps each registered leaf to the actions that supply its value.
func nestedActionIDs(component Component, contract Contract) map[string][]string {
	var actions map[string][]string
	for field, paths := range component.Members {
		for _, action := range contract.Actions {
			if action.Field != field {
				continue
			}
			var value any
			if json.Unmarshal(action.Value, &value) != nil {
				continue
			}
			found := map[string]bool{}
			collectMemberPaths(value, "", found)
			for _, path := range paths {
				if found[path] {
					if actions == nil {
						actions = make(map[string][]string)
					}
					full := field + path
					actions[full] = append(actions[full], action.ID)
				}
			}
		}
	}
	return actions
}

func checkNestedActions(component Component, contract Contract) error {
	actions := nestedActionIDs(component, contract)
	var missing []string
	for field, paths := range component.Members {
		for _, path := range paths {
			if len(actions[field+path]) == 0 {
				missing = append(missing, field+path)
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	var problems []error
	for _, name := range missing {
		problems = append(problems, fmt.Errorf("public nested member has no typed edit: %s", name))
	}
	return errors.Join(problems...)
}

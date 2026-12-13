//go:build !aego_runtime

package docs

import "maps"

// SetNavigationIcons copies host icon overrides before the first documentation view uses the registry.
func (r *Registry) SetNavigationIcons(tasks, references map[string]string) {
	r.navTasks = maps.Clone(tasks)
	r.navReferences = maps.Clone(references)
}

// NavigationTaskIcon is the task-specific override, before entry metadata.
func (r *Registry) NavigationTaskIcon(id string) string {
	if r == nil {
		return ""
	}
	return r.navTasks[id]
}

// NavigationReferenceIcon is the reference override, after entry metadata.
func (r *Registry) NavigationReferenceIcon(id string) string {
	if r == nil {
		return ""
	}
	return r.navReferences[id]
}

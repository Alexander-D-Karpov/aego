package agent

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/project"
)

func TestAgentTargetDefaults(t *testing.T) {
	s := materialSession(t)
	get := func(layer, key string) projectValue {
		t.Helper()
		result := materialCommand(t, s, "project.get", Args{"section": "defaults", "layer": layer})
		return result.Value.(map[string]projectValue)[key]
	}
	const limit = "display.frameLimit"
	const scale = "display.renderScale"
	start := s.Project.Revision()
	set := Args{"section": "defaults", "layer": "web", "field": limit, "value": "0", "revision": start, "dry-run": true}
	preview := materialCommand(t, s, "project.set", set)
	if !preview.DryRun || len(preview.Changes) != 1 || s.Project.Revision() != start {
		t.Fatal(preview)
	}
	delete(set, "dry-run")
	result := materialCommand(t, s, "project.set", set)
	if result.Revision == start || get("web", limit).Explicit != "0" || get("desktop", limit).Explicit != "" {
		t.Fatal(result)
	}
	if _, err := Run(s, "project.set", set); !errs.Has(err, errs.RevisionConflict) || !strings.Contains(err.Error(), result.Revision) {
		t.Fatal("stale write", err)
	}
	delete(set, "revision")
	set["field"] = "display.preset"
	set["value"] = "Low"
	materialCommand(t, s, "project.set", set)
	if v := get("web", scale); v.Source != "Low" || v.Effective != "0.65" {
		t.Fatal(v)
	}
	for _, q := range []string{"fps", "кадры", limit} {
		got := materialCommand(t, s, "project.get", Args{"section": "defaults", "layer": "web", "compare": "desktop", "schema": true, "search": q})
		v := got.Value.(map[string]projectValue)[limit]
		if v.Schema == nil || v.Schema.Min == nil || *v.Schema.Min != 0 || v.Compare == nil || v.Compare.Explicit != "" || !strings.Contains(strings.Join(v.Schema.Script, " "), "GetInt") {
			t.Fatalf("%s: %+v", q, v.Schema)
		}
	}
	set["field"] = scale
	set["value"] = "0.8"
	applied := materialCommand(t, s, "project.set", set)
	if len(applied.Changes) != 3 || get("web", scale).Effective != "0.8" || get("web", "display.maxPixelRatio").Effective != "1" {
		t.Fatal(applied)
	}
	set["reset"] = true
	delete(set, "value")
	materialCommand(t, s, "project.set", set)
	if get("web", scale).Explicit != "" {
		t.Fatal("reset")
	}
	loaded, err := project.Load(s.Project.Root)
	if err != nil || loaded.Revision() != s.Project.Revision() {
		t.Fatal("reopen", err)
	}
	for _, bad := range []Args{
		{"section": "defaults", "layer": "unknown", "field": limit, "value": "0"},
		{"section": "defaults", "field": limit, "value": "1.2"},
		{"section": "defaults", "field": limit, "value": "3", "reset": true},
		{"section": "defaults", "field": "ext.missing", "value": "true"},
		{"section": "physics", "layer": "web", "field": "gravity", "value": "[1,2]"},
	} {
		if _, err := Run(s, "project.set", bad); err == nil || s.Project.Revision() != loaded.Revision() {
			t.Fatal("bad input", bad, err)
		}
	}
}

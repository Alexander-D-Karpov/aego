package site

import (
	"encoding/json"
	"fmt"
	"strings"

	"aego/engine/docs/democheck"
)

// Carry typed edits as complete JSON payloads so JS never rounds a seed or layer mask.
type experiment struct {
	Setup  []string                `json:"setup,omitempty"`
	Edit   string                  `json:"edit,omitempty"`
	Toggle *democheck.ScriptToggle `json:"toggle,omitempty"`
	Tool   string                  `json:"tool,omitempty"`
	Inputs []democheck.InputStep   `json:"inputs,omitempty"`
	Fields []string                `json:"fields"`
}

func (b *builder) experiments(c *strings.Builder, demo *DemoInfo) {
	if demo == nil || len(demo.Actions) == 0 {
		return
	}
	prefix := demo.ComponentID + "."
	warmup := demo.WarmupFrames
	if warmup == 0 {
		warmup = 4
	}
	edit := func(field string, value json.RawMessage) string {
		data, err := json.Marshal(map[string]any{"component": demo.ComponentID, "field": strings.TrimPrefix(field, prefix), "value": value})
		if err != nil {
			panic(err)
		}
		return string(data)
	}
	var options strings.Builder
	for i, a := range demo.Actions {
		trial := experiment{Toggle: a.ScriptToggle, Tool: a.Author}
		for _, e := range a.Setup {
			trial.Setup = append(trial.Setup, edit(e.Field, e.Value))
		}
		if a.Field != "" {
			trial.Edit = edit(a.Field, a.Value)
		}
		if (a.Field != "" || a.ScriptToggle != nil) && (len(a.Keys) > 0 || len(a.Inputs) > 0) {
			trial.Inputs = append(trial.Inputs, democheck.InputStep{Frames: warmup})
		}
		trial.Inputs = append(trial.Inputs, a.Inputs...)
		if len(a.Inputs) == 0 || a.Frames > 0 || len(a.Keys) > 0 {
			frames := a.Frames
			if frames == 0 {
				frames = warmup
			}
			trial.Inputs = append(trial.Inputs, democheck.InputStep{Keys: a.Keys, Frames: frames})
		}
		label := strings.TrimPrefix(a.Field, prefix)
		if label != "" && len(a.Value) > 0 && len(a.Value) <= 24 {
			label += " = " + string(a.Value)
		}
		for _, e := range a.Expected {
			trial.Fields = append(trial.Fields, e.Observable)
			if label == "" {
				label = strings.TrimPrefix(e.Observable, prefix)
			}
		}
		for _, tool := range demo.AuthorTools {
			if tool.ID == a.Author {
				label = b.tr(tool.Label)
			}
		}
		if a.ScriptToggle != nil {
			label = b.tr("Script") + " · " + a.ScriptToggle.Script
		}
		var shortcuts []string
		for _, step := range trial.Inputs {
			if len(step.Keys) != 0 {
				shortcuts = append(shortcuts, strings.Join(step.Keys, " + "))
			}
		}
		if len(shortcuts) > 0 {
			label += " · " + strings.Join(shortcuts, " → ")
		}
		data, err := json.Marshal(trial)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(&options, `<option data-action="%s" value="%s">%d. %s</option>`, esc(a.ID), esc(string(data)), i+1, esc(label))
	}
	fmt.Fprintf(c, `<div class="try-experiment" hidden data-warmup="%d"><div class="try-bar"><label>%s <select>%s</select></label><button type="button" class="try-run">%s</button></div><small>%s</small><output></output></div>`, warmup, b.tr("Experiment"), options.String(), b.tr("Run from start"), b.tr("Each run resets the scene and replaces your edits."))
}

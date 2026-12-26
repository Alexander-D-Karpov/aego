package site

import (
	"encoding/json"
	"fmt"
	"strings"

	"go.akarpov.ru/aego/engine/docs/democheck"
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
	for _, a := range demo.Actions {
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
		title := a.Title[b.lang]
		if title == "" {
			title = a.Title["en"]
		}
		if title != "" {
			label = title
		} else if a.Field == "" && a.ScriptToggle == nil && a.Author == "" {
			label = strings.ReplaceAll(a.ID, "-", " ") + " · " + label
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
		kind := "action"
		if a.Field != "" {
			kind = "field"
		}
		fmt.Fprintf(&options, `<option data-action="%s" value="%s" data-kind="%s" data-featured="%t">%s</option>`, esc(a.ID), esc(string(data)), kind, title != "", esc(label))
	}
	fmt.Fprintf(c, `<section class="try-experiment" hidden data-warmup="%d" aria-label="%s">
<div class="try-filters"><strong>%s</strong>`, warmup, b.tr("Experiment"), b.tr("Experiment"))
	for _, filter := range []struct{ id, label string }{{"all", "All"}, {"featured", "Highlights"}, {"field", "Properties"}, {"action", "Actions"}} {
		fmt.Fprintf(c, `<button type="button" data-filter="%s" aria-pressed="%t">%s</button>`, filter.id, filter.id == "all", b.tr(filter.label))
	}
	fmt.Fprintf(c, `</div><div class="try-choices"><button type="button" data-step="-1" aria-label="%s">‹</button><select aria-label="%s">%s</select><button type="button" data-step="1" aria-label="%s">›</button><button type="button" class="try-run">%s</button></div>
<small>%s</small><output></output></section>`, b.tr("Previous experiment"), b.tr("Experiment"), options.String(), b.tr("Next experiment"), b.tr("Run from start"), b.tr("Each run resets the scene and replaces your edits."))
}

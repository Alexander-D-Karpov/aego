package editor

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/ui/widgets"
)

func (v *graphView) testPanel(c *column) {
	ui := c.ui
	p := &v.panel
	var entries []string
	for _, n := range v.parsed.Blocks {
		if n.Head == "entry" {
			name, _ := n.Field("name")
			entries = append(entries, name.Str)
		}
	}
	p.entry = min(p.entry, len(entries)-1)
	if v.liveRoute(c) {
		return
	}
	c.title(i18n.Tr("editor.dialogue.sandbox", "Private test · no game writes"))
	if widgets.Combo(ui, ui.ID("entry"), c.row(), &p.entry, entries, false) {
		v.preview = nil
		v.report = nil
	}
	p.scenario.Entry = entries[p.entry]
	v.initialContext(c)
	v.readLanguages()
	if v.lines.table != nil {
		widgets.Combo(ui, ui.ID("previewLocale"), c.row(), &p.debug.language, []string{"ID", "EN", "RU"}, false)
	}
	left, right := halves(c.row())
	if widgets.ButtonRect(ui, ui.ID("start"), left, i18n.Tr("editor.dialogue.start", "Start")) {
		p.scenario.From = ""
		v.recordTrial(nil)
		v.stopAtBreak(0)
	}
	if widgets.ButtonRect(ui, ui.ID("explore"), right, i18n.Tr("editor.dialogue.check", "Check")) {
		p.scenario.From = ""
		report, err := v.graph.Explore([]dialogue.Trial{p.scenario}, 1, 128)
		v.editErr = err
		if err == nil {
			v.report = &report
		}
	}
	if p.hasRoute && c.button("repeat", fmt.Sprintf("%s · %d/%d", i18n.Tr("editor.dialogue.repeat", "Replay"), p.at, len(p.path))) {
		v.replayTrial(p.path)
		v.stopAtBreak(0)
	}
	if r := v.preview; r != nil {
		if p.debug.inside {
			v.tracePanel(c)
			return
		}
		state := r.Snapshot()
		if event := r.Event(); event != "" {
			c.title("|| " + event)
		}
		if state.Remaining > 0 {
			c.title(fmt.Sprintf("%d %s", state.Remaining, i18n.Tr("editor.dialogue.ticks", "ticks left")))
		}
		for i := 0; i < r.Count(); i++ {
			if opt, ok := r.Offer(i); ok && !opt.Enabled {
				c.title("× " + v.localize(opt.Text) + " · " + v.localize(opt.Reason))
			}
		}
		c.title(fmt.Sprintf("P%d · %s · %s", state.Player+1, r.Phase(), r.Node()))
		if text := r.Text(); text != "" {
			line := r.CurrentLine()
			if line.NameKey != "" {
				c.title(v.localize(line.NameKey) + " · " + line.Emotion)
			}
			c.title(v.localize(text))
		}
		if command, arg := r.Command(); command != "" {
			c.title(command + "(" + arg + ")")
			c.title(i18n.Tr("editor.dialogue.mock", "Choose a simulated outcome"))
		}
		if result := r.Result(); result != "" {
			c.title("→ " + result)
		}
		for routeIndex, step := range r.Routes() {
			name := step.Edge
			if step.Option != "" {
				name = step.Option
				if p.debug.language != 0 {
					for i := 0; i < r.Count(); i++ {
						if o, ok := r.Offer(i); ok && o.ID == step.Option {
							name = v.localize(o.Text)
							break
						}
					}
				}
			}
			if step.Payload != "" {
				v.editSample(c, r, &step)
				name = step.Event + " " + step.Payload
			}
			if c.button(fmt.Sprintf("take:%s:%d", step.Edge, routeIndex), name) {
				prev := len(p.debug.log.Visits)
				p.path = append(p.path[:p.at], step)
				v.replayTrial(p.path)
				v.stopAtBreak(prev)
				return
			}
		}
		if p.at > 0 && c.button("back", i18n.Tr("editor.dialogue.back", "Previous step")) {
			p.path = p.path[:p.at-1]
			v.replayTrial(p.path)
			return
		}
		if c.button("trace", i18n.Tr("editor.dialogue.trace", "Step through nodes")) {
			v.showVisit(0)
			return
		}
		for _, f := range state.Stack {
			c.title("→ " + f.Call)
		}
		for _, field := range variables(v.parsed) {
			name := stringValue(field, "name")
			if x, err := r.Value(name); err == nil {
				c.title(name + " = " + aetext.FormatValue(x))
			}
		}
		c.title(fmt.Sprintf("%s · %d", i18n.Tr("editor.dialogue.visited", "Visited"), len(state.Visited)))
		for _, s := range p.path[max(0, p.at-12):p.at] {
			c.title(s.Node + " → " + s.Edge + " " + s.Payload)
		}
	}
	if v.selected != "" {
		c.title(i18n.Tr("editor.dialogue.fresh", "Fresh stack and visits, current inputs"))
		if c.button("fromNode", i18n.Tr("editor.dialogue.from", "Start here")+" · "+v.selected) {
			p.scenario.From = v.selected
			v.recordTrial(nil)
			p.scenario.From = ""
			return
		}
		v.toggleBreak(c)
	}
	if report := v.report; report != nil {
		c.title(fmt.Sprintf("%s %d / %d", i18n.Tr("editor.dialogue.nodes", "Nodes"), len(report.Nodes), len(v.cards)))
		c.title(fmt.Sprintf("%s %d / %d", i18n.Tr("editor.dialogue.states", "States"), report.Expanded, report.Budget))
		if report.Truncated {
			c.title(i18n.Tr("editor.dialogue.limited", "Search limit reached"))
		}
		for i, route := range report.Finals {
			if c.button(fmt.Sprintf("route:%d", i), "→ "+route.Result) {
				v.recordTrial(route.Steps)
			}
		}
		if route := report.DeadEnd; route != nil {
			c.title(route.Issue)
		}
		if len(report.Missing) > 0 {
			c.title(i18n.Tr("editor.dialogue.missing", "Untried edges"))
			c.title(strings.Join(report.Missing, ", "))
		}
		for _, cond := range report.Conditions {
			c.title(cond)
		}
	}
}

func (v *graphView) editSample(c *column, r *dialogue.Run, step *dialogue.RouteStep) {
	node := v.parsed.Blocks[v.index[r.Node()]]
	name := stringValue(node, "receive")
	for _, field := range variables(v.parsed) {
		if stringValue(field, "name") != name {
			continue
		}
		switch stringValue(field, "type") {
		case "bool", "enum":
			return
		}
		p := &v.panel
		if p.payload.Kind == aetext.VInvalid {
			p.payload, _ = field.Field("default")
		}
		c.title(name)
		if value, changed, err := scalar(c, "payload:"+name, field, p.payload); err != nil {
			v.editErr = err
		} else if changed {
			p.payload = value
		}
		step.Payload = aetext.FormatValue(p.payload)
		return
	}
}

func (v *graphView) recordTrial(steps []dialogue.RouteStep) {
	p := &v.panel
	p.recorded = p.scenario
	p.recorded.Parameters = slices.Clone(p.scenario.Parameters)
	p.recorded.Globals = slices.Clone(p.scenario.Globals)
	p.hasRoute = true
	p.path = slices.Clone(steps)
	v.replayTrial(p.path)
}

func (v *graphView) replayTrial(path []dialogue.RouteStep) {
	scenario := v.panel.scenario
	if v.panel.hasRoute {
		scenario = v.panel.recorded
	}
	run, at, log, err := v.graph.Inspect(scenario, path)
	v.panel.debug.log = log
	v.panel.payload = aetext.Value{}
	v.panel.debug.inside = false
	v.panel.at = at
	v.preview = run
	v.editErr = err
	if run != nil {
		v.focusCard(run.Node())
	}
}

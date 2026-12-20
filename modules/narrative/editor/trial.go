package editor

import (
	"aego/format/aetext"
	"fmt"
	"slices"
	"strings"

	"aego/engine/i18n"
	"aego/format/dialogue"
	"aego/ui/widgets"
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
	c.title(i18n.Tr("editor.dialogue.sandbox", "Private test · no game writes"))
	if widgets.Combo(ui, ui.ID("entry"), c.row(), &p.entry, entries, false) {
		v.preview = nil
		v.report = nil
	}
	p.scenario.Entry = entries[p.entry]
	v.initialContext(c)
	left, right := halves(c.row())
	if widgets.ButtonRect(ui, ui.ID("start"), left, i18n.Tr("editor.dialogue.start", "Start")) {
		v.recordTrial(nil)
	}
	if widgets.ButtonRect(ui, ui.ID("explore"), right, i18n.Tr("editor.dialogue.check", "Check")) {
		report, err := v.graph.Explore([]dialogue.Trial{p.scenario}, 1, 128)
		v.editErr = err
		if err == nil {
			v.report = &report
		}
	}
	if p.hasRoute && c.button("repeat", fmt.Sprintf("%s · %d/%d", i18n.Tr("editor.dialogue.repeat", "Replay"), p.at, len(p.path))) {
		v.replayTrial(p.path)
	}
	if r := v.preview; r != nil {
		state := r.Snapshot()
		if event := r.Event(); event != "" {
			c.title("⏸ " + event)
		}
		if state.Remaining > 0 {
			c.title(fmt.Sprintf("%d %s", state.Remaining, i18n.Tr("editor.dialogue.ticks", "ticks left")))
		}
		for i := 0; i < r.Count(); i++ {
			if opt, ok := r.Offer(i); ok && !opt.Enabled {
				c.title("× " + opt.Text + " · " + opt.Reason)
			}
		}
		c.title(string(r.Phase()) + " · " + r.Node())
		if text := r.Text(); text != "" {
			c.title(text)
		}
		if command, arg := r.Command(); command != "" {
			c.title(command + "(" + arg + ")")
		}
		if result := r.Result(); result != "" {
			c.title("✓ " + result)
		}
		for _, step := range r.Routes() {
			name := step.Edge
			if step.Option != "" {
				name = step.Option
			}
			if c.button("take:"+step.Edge, name) {
				p.path = append(p.path[:p.at], step)
				v.replayTrial(p.path)
				return
			}
		}
		if p.at > 0 && c.button("back", i18n.Tr("editor.dialogue.back", "Previous step")) {
			p.path = p.path[:p.at-1]
			v.replayTrial(p.path)
			return
		}
		for _, field := range variables(v.parsed) {
			name := stringValue(field, "name")
			if x, err := r.Value(name); err == nil {
				c.title(name + " = " + aetext.FormatValue(x))
			}
		}
		c.title(fmt.Sprintf("%s · %d", i18n.Tr("editor.dialogue.visited", "Visited"), len(state.Visited)))
		for _, s := range p.path[:p.at] {
			c.title(s.Node + " → " + s.Edge)
		}
	}
	if report := v.report; report != nil {
		c.title(fmt.Sprintf("%s %d / %d", i18n.Tr("editor.dialogue.nodes", "Nodes"), len(report.Nodes), len(v.cards)))
		c.title(fmt.Sprintf("%s %d / %d", i18n.Tr("editor.dialogue.states", "States"), report.Expanded, report.Budget))
		if report.Truncated {
			c.title(i18n.Tr("editor.dialogue.limited", "Search limit reached"))
		}
		for i, route := range report.Finals {
			if c.button(fmt.Sprintf("route:%d", i), "▶ "+route.Result) {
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
	run, at, err := v.graph.Replay(scenario, path)
	v.panel.at = at
	v.preview = run
	v.editErr = err
	if run != nil {
		v.focusCard(run.Node())
	}
}

package editor

import (
	"fmt"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/ui/widgets"
)

type routeDebug struct {
	log                      *dialogue.Inspection
	at, language             int
	inside, live, conditions bool
	breaks                   map[string]bool
}

func (v *graphView) localize(key string) string {
	if lang := v.panel.debug.language; lang > 0 {
		if translated := v.lines.translated(key, []string{"", "en", "ru"}[lang]); translated != "—" {
			return translated
		}
	}
	return key
}

func (v *graphView) showVisit(i int) {
	d := &v.panel.debug
	if d.log == nil || uint(i) >= uint(len(d.log.Visits)) {
		return
	}
	d.inside = true
	d.at = i
	v.focusCard(d.log.Visits[i].Node)
}

func (v *graphView) stopAtBreak(first int) bool {
	d := &v.panel.debug
	if d.log == nil || v.editErr != nil || v.preview == nil {
		return false
	}
	for i := first; i < len(d.log.Visits); i++ {
		s := &d.log.Visits[i]
		if d.breaks[s.Node] || d.conditions && len(s.Conditions) > 0 {
			v.showVisit(i)
			return true
		}
	}
	return false
}

func (v *graphView) toggleBreak(c *column) {
	d := &v.panel.debug
	if d.breaks == nil {
		d.breaks = make(map[string]bool)
	}
	pause := d.breaks[v.selected]
	if widgets.ToggleButton(c.ui, c.ui.ID("stopNode"), c.row(), i18n.Tr("editor.dialogue.stop_node", "Break at")+" · "+v.selected, &pause) {
		if pause {
			d.breaks[v.selected] = true
		} else {
			delete(d.breaks, v.selected)
		}
	}
	widgets.ToggleButton(c.ui, c.ui.ID("stopConditions"), c.row(), i18n.Tr("editor.dialogue.stop_cond", "Break on conditions"), &d.conditions)
}

func (v *graphView) tracePanel(c *column) {
	d := &v.panel.debug
	visits := d.log.Visits
	s := &visits[d.at]
	c.title(fmt.Sprintf("%d / %d  ·  %s  ·  %s", d.at+1, len(visits), s.Kind, s.Node))
	a, b := halves(c.row())
	if d.at > 0 && widgets.ButtonRect(c.ui, c.ui.ID("prevNode"), a, i18n.Tr("editor.dialogue.prev_node", "← Node")) {
		v.showVisit(d.at - 1)
		return
	}
	if d.at+1 < len(visits) && widgets.ButtonRect(c.ui, c.ui.ID("nextNode"), b, i18n.Tr("editor.dialogue.next_node", "Node →")) {
		v.showVisit(d.at + 1)
		return
	}
	a, b = halves(c.row())
	if widgets.ButtonRect(c.ui, c.ui.ID("nextStop"), a, i18n.Tr("editor.dialogue.continue", "Continue")) {
		if !v.stopAtBreak(d.at + 1) {
			v.finishTrace()
		}
		return
	}
	if widgets.ButtonRect(c.ui, c.ui.ID("leave"), b, i18n.Tr("editor.dialogue.preview", "To preview")) {
		v.finishTrace()
		return
	}
	c.title(fmt.Sprintf("%s %d · %s %d", i18n.Tr("editor.dialogue.choice_index", "Decision"), s.Decision, i18n.Tr("editor.dialogue.depth", "Depth"), s.Depth))
	if s.Edge != "" {
		c.title("→ " + s.Edge)
	}
	for _, cond := range s.Conditions {
		c.title("? " + cond)
	}
	for _, x := range s.Changes {
		c.title(x.Name + "   " + aetext.FormatValue(x.Before) + " → " + aetext.FormatValue(x.After))
	}
	if d.log.Truncated {
		c.title(i18n.Tr("editor.dialogue.trace_limit", "Trace limit reached"))
	}
	if v.preview.Phase() == dialogue.Failed {
		c.title(i18n.Tr("editor.dialogue.rolled", "Failed step rolled back"))
	}
	if s.Depth > 0 && c.button("stepOut", i18n.Tr("editor.dialogue.stepout", "Step out of call")) {
		for i := d.at + 1; i < len(visits); i++ {
			if visits[i].Depth < s.Depth {
				v.showVisit(i)
				return
			}
		}
		v.finishTrace()
		return
	}
	v.toggleBreak(c)
	for i := max(0, d.at-3); i < min(len(visits), d.at+6); i++ {
		prefix := "   "
		if i == d.at {
			prefix = "> "
		}
		if d.breaks[visits[i].Node] {
			prefix += "* "
		}
		if c.button(fmt.Sprintf("goVisit:%d", i), fmt.Sprintf("%s%d · %s", prefix, i+1, visits[i].Node)) {
			v.showVisit(i)
			return
		}
	}
}

func (v *graphView) finishTrace() {
	v.panel.debug.inside = false
	v.focusCard(v.preview.Node())
}

func (v *graphView) liveRoute(c *column) bool {
	d := &v.panel.debug
	s := narrative.Of(v.ed.PlayWorld())
	if s == nil {
		d.live = false
		return false
	}
	widgets.ToggleButton(c.ui, c.ui.ID("live"), c.row(), i18n.Tr("editor.dialogue.live", "Live game · read only"), &d.live)
	if !d.live {
		return false
	}
	p := &v.panel.scenario.Player
	if widgets.Combo(c.ui, c.ui.ID("liveSeat"), c.row(), p, []string{"P1", "P2", "P3", "P4"}, false) {
		v.panel.scenario.Globals = nil
		v.preview = nil
		v.report = nil
	}
	x, ok := s.Observe(v.doc.Asset, *p)
	if !ok {
		c.title(i18n.Tr("editor.dialogue.no_live", "No matching session"))
		return true
	}
	if v.graph.Revision() != x.Revision {
		c.title(i18n.Tr("editor.dialogue.other_build", "The game uses a different revision"))
	}
	c.title(fmt.Sprintf("%s  ·  %s  ·  #%d", x.Owner, x.OwnerID.Short(), x.State.Run))
	if c.button("liveFocus", string(x.State.Phase)+" · "+x.State.Node) {
		v.focusCard(x.State.Node)
	}
	if x.Wait != "" {
		c.title("|| " + x.Wait)
	}
	if x.State.Remaining > 0 {
		c.title(fmt.Sprintf("%d %s", x.State.Remaining, i18n.Tr("editor.dialogue.ticks", "ticks left")))
	}
	for _, o := range x.Offers {
		label := o.ID + " · " + o.Text
		if !o.Enabled {
			label = "× " + label + " · " + o.Reason
		}
		c.title(label)
	}
	for _, f := range x.State.Stack {
		c.title("→ " + f.Call)
	}
	for _, f := range variables(v.parsed) {
		name := stringValue(f, "name")
		value, err := s.ObserveValue(v.doc.Asset, *p, name)
		if err == nil {
			c.title(name + " = " + aetext.FormatValue(value))
		} else {
			c.title(err.Error())
		}
	}
	return true
}

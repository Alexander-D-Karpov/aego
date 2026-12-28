package scripteditor

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const CommandStopFilter = "code.stop_filter"

type stopPicker struct {
	open         bool
	generation   uint64
	options      []debugger.Filter
	owner        string
	selectedOnly bool
	codeSearch
}

func filterKind(kind string) string {
	switch kind {
	case "function":
		return i18n.Tr("editor.scripteditor.filter_function", "Function")
	case "signal":
		return i18n.Tr("editor.scripteditor.filter_signal", "Signal")
	case "event":
		return i18n.Tr("editor.scripteditor.filter_event", "Event")
	case "fault":
		return i18n.Tr("editor.scripteditor.filter_fault", "Error code")
	}
	return ""
}

func (p *Panel) stopFilters(ui *core.Context, anchor mathx.Rect) {
	id := core.IDSeq(p.fid, 856)
	s := p.host.debug.session
	d := &p.debug.filters
	if d.open {
		*d = stopPicker{generation: s.Generation, options: s.FilterOptions()}
		if sel := p.host.d.Selection; sel != nil {
			if nodes := sel.Selected(); len(nodes) == 1 && !nodes[0].IsZero() {
				d.owner = nodes[0].String()
			}
		}
		current := s.Filter()
		d.selectedOnly = current.Node != "" && d.owner == current.Node
		title := i18n.Tr("editor.scripteditor.filter_off", "Clear stop filter")
		if current.Kind != "" {
			title += " · " + filterKind(current.Kind) + " · " + current.Name
			if current.Node != "" {
				title += " · " + current.Node[:8]
			}
		}
		d.labels = append(d.labels, title)
		for _, f := range d.options {
			label := filterKind(f.Kind) + " · " + f.Name
			if f.Kind == "fault" {
				if help, ok := diag.Localized(f.Name); ok {
					label += " · " + help.What
				}
			}
			d.labels = append(d.labels, label)
		}
		d.filter()
		p.openSearch(ui, id, anchor)
		if enterKey(ui) {
			return
		}
	}
	if !p.beginSearch(ui, id, 465) {
		*d = stopPicker{}
		return
	}
	defer ui.EndPopup()
	if d.generation != s.Generation {
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.filter_changed", "Scripts changed. Reopen the filter list."))
		return
	}
	reserved := float32(3)
	if d.owner != "" {
		reserved++
		label := i18n.Tr("editor.scripteditor.filter_owner", "Only selected node {id}", i18n.Str("id", d.owner[:8]))
		if widgets.Checkbox(ui, label, &d.selectedOnly) {
			ui.SetFocus(core.IDSeq(id, 1))
		}
	}
	d.list(ui, id, reserved, nil, func(i int) {
		var q debugger.Filter
		if i != 0 {
			q = d.options[i-1]
			if d.selectedOnly || ui.Primary() {
				if d.owner == "" {
					p.flash(ui.Time, i18n.Tr("editor.scripteditor.filter_select_owner", "Select one node before opening the filter list."))
					return
				}
				q.Node = d.owner
			}
		}
		if err := s.SetFilter(q); err != nil {
			p.flash(ui.Time, err.Error())
			return
		}
		ui.ClosePopup(id)
		ui.CancelFocus()
		p.wantFocus = true
	})
}

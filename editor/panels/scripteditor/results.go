package scripteditor

import (
	"fmt"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type testPicker struct {
	requested               bool
	query                   string
	scroll, stackScroll     float32
	cursor, expanded, frame int
}

func (p *Panel) closeResults(ui *core.Context, id core.ID) {
	if !ui.PopupOpen(id) {
		return
	}
	ui.ClosePopup(id)
	if ui.Focus() == core.IDSeq(id, 1) {
		ui.CancelFocus()
	}
}

func (p *Panel) resultLocation(ui *core.Context, id core.ID, loc context.Location) {
	p.closeResults(ui, id)
	h := p.host
	req, rev := p.request(), p.doc.Code.Rev()
	h.queue = append(h.queue, func() {
		if p.requestCurrent(req) && h.owns(p) && p.doc.Code.Rev() == rev && h.d.Tests != nil && !h.d.Tests.Stale && h.d.Tests.Request.File == req.path {
			h.goTo(loc, true)
		}
	})
}

func (p *Panel) repeatTest(ui *core.Context, id core.ID, req context.TestRequest, name string) {
	if !context.IsTestFixture(req.File) {
		req.Case = name
	}
	p.closeResults(ui, id)
	if err := p.host.d.RunTests(req); err != nil {
		p.flash(ui.Time, err.Error())
	}
}

func (p *Panel) testErrors(ui *core.Context, id core.ID, run context.TestRun) {
	label := ui.Cursor().Next(0)
	ui.TextIn(label, widgets.Elide(ui, run.Error, label.W), ui.Theme.Error, core.AlignLeft)
	key := core.IDSeq(id, 3)
	ui.MouseOver(key, label)
	widgets.Tooltip(ui, key, run.Error)
	d := &p.tests.testPicker
	if widgets.SearchField(ui, core.IDSeq(id, 1), ui.Cursor().Next(0), &d.query) {
		d.cursor, d.scroll = 0, 0
	}
	q := strings.ToLower(strings.TrimSpace(d.query))
	var rows []int
	for i, v := range run.Diagnostics {
		if v.Error && v.Path != "" && (q == "" || strings.Contains(strings.ToLower(v.Code+" "+v.Path+" "+v.Message), q)) {
			rows = append(rows, i)
		}
	}
	if len(rows) == 0 {
		if q != "" {
			widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.no_matches_for", "No matches for {query}", i18n.Str("query", d.query)))
		}
		return
	}
	line := ui.Theme.RowHeight
	box := ui.Cursor().Next(min(line*float32(min(9, len(rows))), max(line, ui.Size().Y-4*line)))
	moveListCursor(ui, &d.cursor, &d.scroll, len(rows), line, box.H)
	jump := func(i int) {
		v := run.Diagnostics[rows[i]]
		p.resultLocation(ui, id, context.At(v.Path, max(1, v.Line), max(1, v.Col)))
	}
	if enterKey(ui) {
		jump(d.cursor)
		return
	}
	widgets.VirtualList(ui, core.IDSeq(id, 2), box, len(rows), line, &d.scroll, func(i int, r mathx.Rect) {
		v := run.Diagnostics[rows[i]]
		key := core.IDSeq(id, 10+rows[i])
		if ui.Clicked(key, r) {
			jump(i)
		}
		if ui.Hot() == key || i == d.cursor {
			ui.Rect(r, ui.Theme.WidgetHot)
		}
		text := fmt.Sprintf("%s · %s:%d:%d · %s", v.Code, v.Path, v.Line, v.Col, v.Message)
		ui.TextIn(r, widgets.Elide(ui, text, r.W), ui.Theme.Text, core.AlignLeft)
		widgets.Tooltip(ui, key, text)
	})
}

func (p *Panel) pickTest(ui *core.Context, id core.ID, run context.TestRun) {
	d := &p.tests.testPicker
	if widgets.SearchField(ui, core.IDSeq(id, 1), ui.Cursor().Next(0), &d.query) {
		*d = testPicker{query: d.query}
	}
	q := strings.ToLower(strings.TrimSpace(d.query))
	var rows []int
	for i, v := range run.Cases {
		if strings.Contains(strings.ToLower(v.Name+" "+v.Failure), q) {
			rows = append(rows, i)
		}
	}
	if len(rows) == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.no_cases", "No matching tests"))
		return
	}
	row := ui.Theme.RowHeight
	available := max(2, int(ui.Size().Y/row)-3)
	limit := min(9, available)
	d.cursor = min(d.cursor, len(rows)-1)
	var stack []context.TestFrame
	if i := d.expanded - 1; i >= 0 && i < len(run.Cases) {
		stack = run.Cases[i].Stack
		limit = min(limit, max(1, available/2))
	}
	visible := min(limit, len(rows))
	listHeight := row * float32(visible)
	stackHeight := row * float32(min(6, available-visible, len(stack)))
	toggle := func(i int) {
		if d.expanded == rows[i]+1 {
			d.expanded = 0
		} else if len(run.Cases[rows[i]].Stack) > 0 {
			d.expanded = rows[i] + 1
		}
		d.cursor, d.frame, d.stackScroll = i, 0, 0
		stack = nil
		if d.expanded != 0 {
			stack = run.Cases[rows[i]].Stack
			widgets.EnsureVisible(&d.scroll, d.cursor, row, row*float32(min(visible, available/2)))
		}
		stackHeight = row * float32(min(6, max(1, available-visible), len(stack)))
	}
	if len(stack) > 0 {
		moveListCursor(ui, &d.frame, &d.stackScroll, len(stack), row, stackHeight)
	} else {
		moveListCursor(ui, &d.cursor, &d.scroll, len(rows), row, listHeight)
	}
	if ui.KeyPressed(input.KeyTab) {
		if len(run.Cases[rows[d.cursor]].Stack) > 0 {
			toggle(d.cursor)
		}
		ui.SetFocus(core.IDSeq(id, 1))
	} else if enterKey(ui) {
		item := run.Cases[rows[d.cursor]]
		switch {
		case ui.Primary():
			p.repeatTest(ui, id, run.Request, item.Name)
		case len(stack) > 0:
			f := stack[d.frame]
			if f.File != "" && f.Line > 0 {
				p.resultLocation(ui, id, context.At(f.File, f.Line, max(1, f.Column)))
			}
		default:
			p.resultLocation(ui, id, testLocation(item))
		}
		return
	}
	widgets.VirtualList(ui, core.IDSeq(id, 2), ui.Cursor().Next(listHeight), len(rows), row, &d.scroll, func(i int, r mathx.Rect) {
		test := run.Cases[rows[i]]
		action := r
		action.X += r.W - row
		action.W = row
		r.W -= row
		wid := core.IDSeq(id, 10+2*rows[i])
		rerun := core.IDSeq(id, 11+2*rows[i])
		label := "PASS " + test.Name
		color := ui.Theme.Text
		if test.Failure != "" {
			color = ui.Theme.Error
			label = "FAIL " + test.Name + " · " + test.Failure
		}
		if len(test.Stack) > 0 {
			box := r
			box.W = row
			r.X += row
			r.W -= row
			icon := "nav.forward"
			if d.expanded == rows[i]+1 {
				icon = "ui.close"
			}
			if widgets.IconButton(ui, core.IDSeq(wid, 4), box, icon, i18n.Tr("editor.scripteditor.test_stack", "Show call stack")) {
				toggle(i)
			}
		}
		if ui.Clicked(wid, r) {
			p.resultLocation(ui, id, testLocation(test))
		}
		if ui.Hot() == wid || i == d.cursor {
			ui.Rect(r, ui.Theme.WidgetHot)
		}
		ui.TextIn(r, widgets.Elide(ui, label, r.W), color, core.AlignLeft)
		if test.Seed != "" {
			label += "\n" + i18n.Tr("editor.scripteditor.case_seed", "Test seed {seed}", i18n.Str("seed", test.Seed))
		}
		widgets.Tooltip(ui, wid, label)
		if widgets.IconButtonRect(ui, rerun, action, "play.start") {
			p.repeatTest(ui, id, run.Request, test.Name)
		}
		widgets.Tooltip(ui, rerun, i18n.Tr("editor.scripteditor.run_case", "Run only this test with the same seed"))
	})
	if len(stack) > 0 {
		widgets.VirtualList(ui, core.IDSeq(id, 4), ui.Cursor().Next(stackHeight), len(stack), row, &d.stackScroll, func(n int, r mathx.Rect) {
			f := stack[n]
			key := core.IDSeq(core.IDSeq(id, 5), n)
			label := fmt.Sprintf("%s  ·  %s:%d", f.Function, f.File, f.Line)
			if f.File != "" && f.Line > 0 && ui.Clicked(key, r) {
				p.resultLocation(ui, id, context.At(f.File, f.Line, max(1, f.Column)))
			}
			if ui.Hot() == key || n == d.frame {
				ui.Rect(r, ui.Theme.WidgetHot)
			}
			ui.TextIn(r, widgets.Elide(ui, label, r.W), ui.Theme.Text, core.AlignLeft)
			widgets.Tooltip(ui, key, label)
		})
	}
}

func testLocation(test context.TestCase) context.Location {
	if test.Target == "" {
		return context.At(test.File, max(1, test.Line), 1)
	}
	return context.At(test.Target, max(1, test.TargetLine), 1)
}

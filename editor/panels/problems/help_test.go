package problems

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	issues "go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

type problemNav struct {
	services.Problems
	row    context.ScriptProblem
	extra  []context.ScriptProblem
	opened []context.Location
}

func (n *problemNav) ScriptProblems(dst []context.ScriptProblem) ([]context.ScriptProblem, uint64) {
	dst = append(dst[:0], n.row)
	return append(dst, n.extra...), n.row.ImportRevision
}
func (n *problemNav) Open(l context.Location) { n.opened = append(n.opened, l) }

func TestProblemF1AndAgentSnapshot(t *testing.T) {
	n := &problemNav{row: context.ScriptProblem{Category: "sequence", Code: "SEQ001", Path: "assets/airlock.aesequence", Asset: ids.AssetID{Lo: 9}, ImportRevision: 9007199254740993, Field: "Bridge.active", Error: true, Block: true, Message: "ambiguous priority"}}
	p := New(n, n)
	p.selKey = key(&n.row)
	ui := core.New(text.NewFont(14, 1, 16, 12))
	draw := func(focus bool) {
		var in input.State
		in.ApplyKeyDown(input.KeyF1, 0, 0, false)
		ui.Begin(&in, mathx.V2(720, 320), 1)
		ui.PushCursor(core.Cursor{W: 720, RowH: ui.Theme.RowHeight})
		p.Draw(&services.Frame{UI: ui, Focused: focus}, mathx.Rect{W: 720, H: 320})
		ui.PopCursor()
		ui.End()
	}
	draw(false)
	draw(true)
	if len(n.opened) != 1 || n.opened[0].Target != context.TargetDocs || n.opened[0].Ref != n.row.Code {
		t.Fatal(n.opened)
	}
	_, sel := p.selection()
	snapshot := askPrompt(sel)
	for _, s := range []string{n.row.Code, n.row.Path, n.row.Asset.String(), n.row.Field, `"import_revision":"9007199254740993"`, n.row.Message} {
		if !strings.Contains(snapshot, s) {
			t.Fatalf("missing %q in %s", s, snapshot)
		}
	}
	n.row.Asset.Lo++
	draw(true)
	if _, selected := p.selection(); len(n.opened) != 1 || selected != nil {
		t.Fatal("selection followed a replacement asset")
	}
}

func TestProblemKeyboard(t *testing.T) {
	n := &problemNav{row: context.ScriptProblem{Path: "a.aes", Category: "tests", Line: 1, Code: "AES6001", Error: true}}
	n.extra = append(n.extra, context.ScriptProblem{Path: "b.aes", Line: 10, Error: true})
	for i := 1; i <= 100; i++ {
		n.extra = append(n.extra, context.ScriptProblem{Path: "c.scenario.json", Category: "tests", Code: "scenario", Line: i, Error: true})
	}
	p := New(n, n)
	p.collapsed["b.aes"] = true
	ui := core.New(text.NewFont(14, 1, 16, 12))
	press := func(k input.Scancode, want int) {
		t.Helper()
		var in input.State
		in.ApplyKeyDown(k, 0, 0, false)
		ui.Begin(&in, mathx.V2(600, 220), 1)
		ui.PushCursor(core.Cursor{W: 600, RowH: ui.Theme.RowHeight})
		p.Draw(&services.Frame{UI: ui, Focused: true}, mathx.Rect{W: 600, H: 220})
		ui.PopCursor()
		ui.End()
		if _, pr := p.selection(); pr == nil || pr.Line != want {
			t.Fatalf("%v selected %+v, want line %d", k, pr, want)
		}
	}
	press(input.KeyUp, 100)
	if p.scroll <= 0 {
		t.Fatal("selection outside of viewport")
	}
	press(input.KeyF1, 100)
	press(input.KeyHome, 1)
	press(input.KeyF1, 1)
	press(input.KeyDown, 1)
	press(input.KeyEnter, 1)
	press(input.KeyEnd, 100)
	press(input.KeyUp, 99)
	press(input.KeyKPEnter, 99)
	want := []context.Location{context.DocsAt(context.GuideTests, ""), context.DocsAt("AES6001", "AES6001"), context.At("c.scenario.json", 1, 0), context.At("c.scenario.json", 99, 0)}
	if len(n.opened) != len(want) || p.Opened != 2 {
		t.Fatal(n.opened)
	}
	for i := range want {
		if n.opened[i] != want[i] {
			t.Fatal(i, n.opened[i], want[i])
		}
	}
	p.collapsed["c.scenario.json"] = true
	p.refresh()
	if _, pr := p.selection(); pr != nil {
		t.Fatal("hidden diagnostic still active")
	}
}

func TestProblemSetting(t *testing.T) {
	src := &context.Editor{Problems: issues.New()}
	src.Problems.Add(issues.Source{Revision: func() uint64 { return 1 }, Append: func(rows []issues.Diagnostic) []issues.Diagnostic {
		for _, id := range []string{"display.frameLimit", "narrative.rate"} {
			rows = append(rows, issues.Diagnostic{Owner: "settings", Code: "CFG003", Severity: issues.Error, Message: "invalid value", Subject: issues.Subject{Kind: issues.SubjectSetting, Setting: id}})
		}
		return rows
	}})
	nav := new(problemNav)
	p := New(src, nav)
	ui := core.New(text.NewFont(14, 1, 16, 12))
	press := func(scan input.Scancode) {
		var in input.State
		in.ApplyKeyDown(scan, 0, 0, false)
		ui.Begin(&in, mathx.V2(600, 240), 1)
		ui.PushCursor(core.Cursor{W: 600, RowH: ui.Theme.RowHeight})
		p.Draw(&services.Frame{UI: ui, Focused: true}, mathx.Rect{W: 600, H: 240})
		ui.PopCursor()
		ui.End()
	}
	press(input.KeyHome)
	press(input.KeyDown)
	_, sel := p.selection()
	if sel == nil || len(p.view) != 2 || sel.Setting != p.view[1].Setting || where(sel) == "" || !strings.Contains(askPrompt(sel), sel.Setting) {
		t.Fatalf("settings with the same code collided: %+v", sel)
	}
	p.Focus("Narrative.Rate")
	press(input.KeyHome)
	press(input.KeyEnter)
	press(input.KeyF1)
	if len(p.view) != 1 || len(nav.opened) != 2 || nav.opened[0] != context.SettingAt("narrative.rate") || nav.opened[1] != context.DocsAt(context.GuideSettings, "narrative.rate") {
		t.Fatal(p.view, nav.opened)
	}
}

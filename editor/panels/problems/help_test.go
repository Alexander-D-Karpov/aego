package problems

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

type problemNav struct {
	services.Problems
	row    context.ScriptProblem
	opened []context.Location
}

func (n *problemNav) ScriptProblems(dst []context.ScriptProblem) ([]context.ScriptProblem, uint64) {
	return append(dst[:0], n.row), n.row.ImportRevision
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
	snapshot := askPrompt(p.selected())
	for _, s := range []string{n.row.Code, n.row.Path, n.row.Asset.String(), n.row.Field, `"import_revision":"9007199254740993"`, n.row.Message} {
		if !strings.Contains(snapshot, s) {
			t.Fatalf("missing %q in %s", s, snapshot)
		}
	}
	n.row.Asset.Lo++
	draw(true)
	if len(n.opened) != 1 || p.selected() != nil {
		t.Fatal("selection followed a replacement asset")
	}
}

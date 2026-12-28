package scripteditor

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestCreateFromHistoryPopup(t *testing.T) {
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	in := new(input.State)
	var got context.PlayTest
	src := context.PlayRange{Seed: 1<<63 + 91, Ticks: 55, Revision: 51, Scene: "scenes/reward.aescene"}
	h := &Host{d: Deps{Commands: command.New(), Tests: &context.TestRun{}, PlayRange: func() context.PlayRange { return src }, CreateTest: func(req context.PlayTest) (string, error) {
		got = req
		return "tests/scenarios/earned.scenario.json", nil
	}}}
	p := &Panel{host: h, doc: &document.ScriptDocument{Path: "scripts/demo/reward.aes"}, fid: core.IDOf("test-code")}
	h.active = p
	if err := h.d.Commands.Register(h.historyCommand()); err != nil {
		t.Fatal(err)
	}
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 590, Y: 500}, 1)
		p.toolsHeader(ui, mathx.Rect{W: 200, H: 26}, 195)
		ui.End()
		in.BeginFrame()
	}
	click := func(x, y float32) {
		pos := mathx.Vec2{X: x, Y: y}
		in.ApplyMouseMove(pos, mathx.Vec2{})
		in.ApplyMouseDown(pos, input.MouseLeft)
		frame()
		in.ApplyMouseUp(pos, input.MouseLeft)
		frame()
		frame()
	}
	click(180, 12)
	click(230, 26+ui.Theme.Padding+ui.Theme.RowHeight/2)
	frame()
	if !ui.PopupOpen(core.IDSeq(p.fid, 854)) {
		t.Fatal("no history form")
	}
	row := func(n float32) float32 { return 25 + ui.Theme.Padding + (n+.5)*(ui.Theme.RowHeight+ui.Theme.Spacing) }
	for _, field := range []struct {
		row   float32
		value string
	}{{7, "Player.Reward.Coins"}, {9, "12"}} {
		click(200, row(field.row))
		in.ApplyText([]byte(field.value))
		frame()
	}
	if got.Seed != 0 {
		t.Fatal("created without confirmation")
	}
	click(217, row(10))
	if got.Field != "Player.Reward.Coins" || got.Expected != "12" || got.First != 1 || got.Last != 55 || got.Seed != src.Seed || got.Revision != src.Revision || ui.AnyPopup() || len(h.queue) != 1 {
		t.Fatalf("got %+v, draft %+v queue %d", got, p.tests.history, len(h.queue))
	}
}

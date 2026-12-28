package scripteditor

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestInspectScenarioSteps(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width float32
		skin  theme.Theme
	}{{"narrow", 320, theme.Light()}, {"wide", 1280, theme.Editor()}} {
		t.Run(tc.name, func(t *testing.T) {
			ui := core.New(text.NewFont(14, 1, 18, 14))
			ui.Theme = tc.skin
			in := new(input.State)
			doc := &document.ScriptDocument{Path: "tests/scenarios/reward.scenario.json", Code: code.New([]byte("disk"))}
			doc.Code.Replace(0, 4, "draft")
			reg := command.New()
			h := &Host{d: Deps{Tests: &context.TestRun{}, Commands: reg, RunTests: func(context.TestRequest) error { t.Fatal("ran a game during preview"); return nil }, InspectScenario: func(path string, raw []byte) scenario.Plan {
				if path != doc.Path || string(raw) != "draft" {
					t.Fatal(path, string(raw))
				}
				return scenario.Plan{Seed: "18446744073709551615", FixedHz: 60, Steps: []scenario.Step{
					{Line: 3, Kind: "mark", Tick: 1, Phase: "after", Target: "begin"},
					{Line: 7, Kind: "assert", Tick: 12, Phase: "after", Target: "Player.Coins", Value: "12"},
					{Line: 9, Kind: "assert", Frame: 20, Phase: "after", Target: "Player.Coins", Value: "18"},
				}}
			}}}
			p := &Panel{host: h, doc: doc, fid: core.IDOf("plan")}
			h.active = p
			if err := reg.Register(h.planCommand()); err != nil {
				t.Fatal(err)
			}
			frame := func() {
				ui.Begin(in, mathx.Vec2{X: tc.width, Y: 360}, 1)
				p.toolsHeader(ui, mathx.Rect{W: tc.width, H: 26}, tc.width-4)
				ui.End()
				in.BeginFrame()
			}
			show := func() {
				if err := reg.Run(CommandScenarioPlan); err != nil {
					t.Fatal(err)
				}
				frame()
				frame()
			}
			show()
			in.ApplyText([]byte("coins"))
			frame()
			d := &p.tests.preview
			if len(d.matches) != 2 || d.matches[0] != 1 || d.matches[1] != 2 {
				t.Fatalf("filter %q %v", d.query, d.matches)
			}
			in.ApplyKeyDown(input.KeyDown, 0, 0, false)
			frame()
			if d.selected != 1 {
				t.Fatal(d.selected)
			}
			in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
			frame()
			if len(h.queue) != 1 || ui.AnyPopup() {
				t.Fatal("keyboard navigation", len(h.queue), ui.AnyPopup())
			}
			in = new(input.State)
			show()
			doc.Code.Replace(0, 1, "D")
			in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
			frame()
			if len(h.queue) != 1 || !ui.AnyPopup() {
				t.Fatal("navigated stale steps")
			}
		})
	}
}

func TestSearchExecutedSteps(t *testing.T) {
	request := context.TestRequest{File: "tests/scenarios/reward.scenario.json", Render: true, Movie: context.RecordingRange{After: "granted", Frames: 6, Audio: true}, Seed: 73}
	run := context.TestRun{Request: request, Cases: []context.TestCase{{File: request.File, Seed: "73", Steps: []context.TestStep{
		{Step: 1, Line: 2, Kind: "action", Target: "P1 horizontal", Value: "true"},
		{Step: 2, Line: 3, Kind: "assert", Target: "Player.Coins", Expected: "12", Actual: "12"},
		{Step: 3, Line: 4, Kind: "action", Target: "P1 horizontal", Value: "false"},
	}}}}
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Light()
	in := new(input.State)
	var received []context.TestRequest
	h := &Host{d: Deps{Tests: &run, RunTests: func(r context.TestRequest) error { received = append(received, r); return nil }}}
	p := &Panel{host: h, doc: &document.ScriptDocument{Path: request.File, Code: code.New([]byte("first\ndown\ncheck\nup"))}, fid: core.IDOf("steps")}
	p.tests.hash = p.documentHash()
	h.active = p
	frame := func() {
		ui.Begin(in, mathx.Vec2{X: 320, Y: 260}, 1)
		p.testHeader(ui, mathx.Rect{W: 310, H: 26}, 305)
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
	click(231, 14)
	in.ApplyText([]byte("p1 HORIZONTAL"))
	frame()
	d := &p.tests.results
	if len(d.matches) != 2 || d.matches[1] != 2 {
		t.Fatal(d.query, d.matches)
	}
	in.ApplyKeyDown(input.KeyDown, 0, 0, false)
	frame()
	in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
	frame()
	if len(h.queue) != 1 || ui.AnyPopup() || d.selected != 1 {
		t.Fatal(len(h.queue), d.selected)
	}
	in = new(input.State)
	click(231, 14)
	click(300, 43)
	if len(received) != 1 || received[0] != request {
		t.Fatalf("recording request changed: %+v", received)
	}
	run.Stale = true
	frame()
	if len(d.matches) != 0 || len(d.labels) != 0 {
		t.Fatal("retained outdated results")
	}
}

package sceneview

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/render/view"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestToolbarHoverSurvivesSceneInput(t *testing.T) {
	for _, mode := range []string{"2D", "3D"} {
		t.Run(mode, func(t *testing.T) {
			types := testTypes(t)
			s := scene.New(types, nil, scene.Options{})
			mgr := document.NewManager(document.Options{Root: t.TempDir(), Types: types})
			doc := mgr.New("test.aescene", s)
			ed := &context.Editor{Docs: mgr}
			ui := core.New(text.NewFont(14, 1, 18, 14))
			ui.Theme = theme.Editor()
			p := New(nil, Deps{Docs: ed, Tools: &context.SceneSettings{}, Viewport: &services.Viewport{Overlay: &context.Overlays{}}})
			p.f = &services.Frame{UI: ui}
			p.cur = &world{scene: s}
			p.scale = 1
			if mode == "3D" {
				p.viewMode = Mode3D
			}
			in := &input.State{}
			for i := 0; i < 3; i++ {
				in.BeginFrame()
				in.ApplyMouseMove(mathx.V2(18, 18), mathx.Vec2{})
				ui.Time = float64(i) * 0.4
				ui.Begin(in, mathx.V2(800, 600), 1)
				r := mathx.Rect{W: 800, H: 600}
				p.toolbar(doc, r)
				if mode == "3D" {
					p.input3(doc, r)
				} else {
					p.input(doc, r)
				}
				id := ui.IDInt(300)
				if ui.Hot() != id {
					t.Fatalf("scene input stole toolbar hover: got %v, want %v", ui.Hot(), id)
				}
				if i == 2 && ui.HoverDuration(id) < 0.5 {
					t.Fatal("hover never lasted long enough to show the tooltip")
				}
				ui.End()
			}
		})
	}
}

func TestWorldLinePointerCommitAndCancel(t *testing.T) {
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = theme.Editor()
	doc := &document.SceneDocument{}
	p := &Panel{f: &services.Frame{UI: ui, Focused: true}, rect: mathx.Rect{X: 10, Y: 20, W: 200, H: 100}, scale: 1, view: view.ScreenView(200, 100, 1)}
	in := &input.State{}
	begin, end := mathx.V2(40, 40), mathx.V2(99, 70)
	tick := func(send func(), over bool) {
		in.BeginFrame()
		send()
		ui.Begin(in, mathx.V2(300, 200), 1)
		p.inputLine(doc, ui.ID("view"), over)
		ui.End()
	}
	calls := 0
	arm := func() {
		p.PickWorldLine(doc, func(a, b mathx.Vec2) error {
			calls++
			if a != p.worldAt(begin) || b != p.worldAt(end) {
				t.Fatalf("wrong segment %v..%v", a, b)
			}
			return nil
		})
		tick(func() { in.ApplyMouseDown(begin, input.MouseLeft) }, true)
		if !p.line.dragging {
			t.Fatal("pointer did not start a stroke")
		}
	}
	arm()
	tick(func() { in.ApplyMouseMove(end, end.Sub(begin)) }, true)
	if calls != 0 {
		t.Fatal("preview applied an edit")
	}
	tick(func() { in.ApplyMouseUp(end, input.MouseLeft) }, true)
	if calls != 1 {
		t.Fatalf("release committed %d times", calls)
	}
	arm()
	tick(func() { in.ApplyMouseUp(end, input.MouseLeft) }, false)
	if calls != 1 || p.line.apply != nil {
		t.Fatal("leaving the view committed a stroke")
	}
	arm()
	tick(func() { in.ApplyKeyDown(input.KeyEscape, 0, 0, false) }, true)
	if calls != 1 || p.line.apply != nil || ui.Captured() != 0 {
		t.Fatal("Escape retained the stroke or pointer")
	}
}

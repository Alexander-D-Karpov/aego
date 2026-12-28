package edit

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/editor/panels/watch"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/ui/theme"
)

func TestCodeCoroutineLinks(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			t.Run(lang+"/"+mode, func(t *testing.T) {
				codeWait(t, lang, mode, "frames(6)", "frames(", "links")
			})
		}
	}
}

func checkDebugLinks(t *testing.T, s *Session, click func(float32, float32), step func()) {
	t.Helper()
	ws, ctx, d := s.App.Workspace(), s.App.Context(), s.Scripts.Debugger()
	st := d.Stopped()
	f := st.Stack[d.Selected]
	owner, ok := s.Scripts.FrameOwner(st.ID, d.Selected)
	if !ok {
		t.Fatal("missing owner")
	}
	th := theme.Editor()
	for _, panel := range []string{workspace.Console, workspace.Problems} {
		ctx.Selection.Clear()
		ctx.Code.Goto(context.At(f.File, 1, 1))
		step()
		step()
		doc := ctx.Docs.Script(f.File)
		if doc == nil || doc.Code.Cursor() != 0 {
			t.Fatal("expected first line before navigation")
		}
		ws.Show(panel)
		ws.Focus(panel)
		step()
		step()
		r, ok := ws.Tree.PanelRect(panel)
		if !ok {
			t.Fatal("panel not visible", panel)
		}
		y := r.Y + th.Padding + th.RowHeight*1.5 + th.Spacing
		click(r.X+r.W-th.Padding-th.RowHeight/2, y)
		step()
		sel, ok := ctx.Selection.Active()
		if !ok || sel.Node != owner {
			t.Fatalf("%s expected owner %v got %+v in %+v, y=%v", panel, owner, sel, r, y)
		}
		click(r.X+r.W/2, y)
		step()
		step()
		cursor := doc.Code.Offset(f.Line-1, max(0, f.Point.Column-1))
		if _, ok := ws.Tree.PanelRect(scripteditor.PanelID(f.File)); !ok || doc.Code.Cursor() != cursor || st != d.Stopped() || st.Stack[d.Selected].Coroutine != f.Coroutine {
			t.Fatalf("%s cursor %d want %d visible %t", panel, doc.Code.Cursor(), cursor, ok)
		}
		t.Log(panel, f.File, f.Line, f.Point.Column, f.Coroutine, owner)
	}
}

func checkCoroutineLinks(t *testing.T, s *Session, mode string) {
	pc, d := s.App.Play(), s.Scripts.Debugger()
	st := d.Stopped()
	panel := watch.New(watch.Deps{World: pc.World, Scripts: func() context.ScriptHost { return s.Scripts }})
	panel.PinFrame("other")
	panel.Add("time.Scale < 0.75")
	panel.Add("Player.Health.Max > 0")
	if hit, ok := panel.Check(); !ok || !strings.HasPrefix(hit, "Player.Health.Max = ") {
		t.Fatal("field watch", hit)
	}
	if _, err := s.Scripts.FrameWatch("other"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Scripts.FrameWatch("other("); err == nil {
		t.Fatal("invalid watch accepted")
	}
	in := codeTestInput(s)
	checkDebugLinks(t, s, in.click, func() { s.Step() })
	if mode == "input" {
		in.key(input.KeyF5, 0)
	} else if err := d.Resume(st.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
		t.Fatal(err)
	}
	pc.Tick(1.0 / 60)
	if _, err := s.Scripts.FrameWatch("other"); err == nil || d.Waiting() {
		t.Fatal("frame survived resume")
	}
	if _, ok := s.Scripts.FrameOwner(st.ID, 0); ok {
		t.Fatal("owner survived resume")
	}
	if hit, ok := panel.Check(); ok {
		t.Fatal("repeated watch", hit)
	}
	pc.SetTimeScale(.5)
	pc.Tick(1.0 / 60)
	if hit, ok := panel.Check(); !ok || !strings.HasPrefix(hit, "time.Scale = ") {
		t.Fatal("scale watch", hit)
	}
	if hit, ok := panel.Check(); ok {
		t.Fatal("repeated scale watch", hit)
	}
}

func (in codeInput) click(x, y float32) {
	for _, kind := range []platform.EventKind{platform.EvMouseMove, platform.EvMouseDown, platform.EvMouseUp} {
		in.screen.Push(platform.Event{Kind: kind, Mouse: input.MouseEvent{Button: input.MouseLeft, Pos: mathx.Vec2{X: x, Y: y}}})
		in.session.Step()
	}
}

package scripteditor

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

type filterSelection struct {
	services.Selection
	nodes []ids.NodeID
}

func (f *filterSelection) Selected() []ids.NodeID { return f.nodes }

func TestCodeFilterPicker(t *testing.T) {
	for _, mode := range []string{"zen", "split", "test-file"} {
		t.Run(mode, func(t *testing.T) {
			ui := core.New(text.NewFont(14, 1, 18, 14))
			in := new(input.State)
			s := new(debugger.Session)
			node := ids.NodeID{Hi: 1 << 60, Lo: 123}
			sel := &filterSelection{nodes: []ids.NodeID{node}}
			h := &Host{debug: debugView{session: s}, d: Deps{Selection: sel, Commands: command.New()}}
			p := &Panel{host: h, doc: &document.ScriptDocument{Path: "scripts/play.aes", Code: code.New(nil)}, fid: core.IDOf("Code filter")}
			h.active = p
			bar := mathx.Rect{}
			switch mode {
			case "split":
				ui.Theme = theme.Light()
				bar = mathx.Rect{W: 70, H: 24}
			case "test-file":
				p.doc.Path = "scripts/play_test.aes"
				h.d.Tests = new(context.TestRun)
				h.d.RunTests = func(context.TestRequest) error { t.Fatal("a palette command started tests"); return nil }
				bar = mathx.Rect{W: 240, H: 24}
			}
			for _, d := range h.debugCommands() {
				if err := h.d.Commands.Register(d); err != nil {
					t.Fatal(err)
				}
			}
			frame := func() {
				ui.Begin(in, mathx.Vec2{X: 280, Y: 160}, 1)
				p.resetToolPopups(ui)
				right := bar.W
				if mode == "zen" {
					p.toolPopups(ui, bar)
				} else {
					right = p.toolsHeader(ui, bar, right)
				}
				p.headerPopups(ui, bar, right)
				ui.End()
				in.BeginFrame()
			}
			key := func(k input.Scancode, mod input.Mods) {
				in.ApplyKeyDown(k, 0, mod, false)
				frame()
				in.ApplyKeyUp(k, 0, 0)
				frame()
			}
			open := func(cmd string, n int) {
				t.Helper()
				if err := h.d.Commands.Run(cmd); err != nil {
					t.Fatal(err)
				}
				key(input.KeyEnter, 0)
				frame()
				id := core.IDSeq(p.fid, n)
				if !ui.PopupOpen(id) || ui.Focus() != core.IDSeq(id, 1) {
					t.Fatal("lost list or focus", cmd)
				}
			}
			find := func() {
				open(CommandStopFilter, 856)
				in.ApplyText([]byte(diag.CodeDivZero))
				frame()
			}
			find()
			key(input.KeyEnter, input.PrimaryMod())
			want := debugger.Filter{Kind: "fault", Name: diag.CodeDivZero, Node: node.String()}
			if ui.AnyPopup() || s.Filter() != want {
				t.Fatal("did not apply scoped error filter", s.Filter())
			}
			open(CommandStopFilter, 856)
			s.Bind(2, nil)
			key(input.KeyEnter, 0)
			if s.Filter() != want {
				t.Fatal("stale selection changed filter")
			}
			key(input.KeyEscape, 0)
			open(CommandStopFilter, 856)
			key(input.KeyEnter, 0)
			if s.Filter() != (debugger.Filter{}) {
				t.Fatal("could not clear filter")
			}
			sel.nodes = nil
			find()
			key(input.KeyEnter, input.PrimaryMod())
			if !ui.AnyPopup() || s.Filter() != (debugger.Filter{}) {
				t.Fatal("missing owner broadened the filter")
			}
			key(input.KeyEnter, 0)
			if s.Filter().Name != diag.CodeDivZero || s.Filter().Node != "" {
				t.Fatal(s.Filter())
			}
			h.LoadDebug(state.Default())
			if s.Filter() != (debugger.Filter{}) {
				t.Fatal("filter survived project change")
			}
			for _, cmd := range []struct {
				id string
				n  int
			}{{"code.breakpoints", 820}, {CommandStopFilter, 856}} {
				open(cmd.id, cmd.n)
				p.resync()
				frame()
				if ui.AnyPopup() || ui.Focus() != 0 {
					t.Fatal("stale popup after reload", cmd.id)
				}
			}
		})
	}
}

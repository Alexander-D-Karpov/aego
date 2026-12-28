package scripteditor

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestScenarioArchivePicker(t *testing.T) {
	for _, mode := range []string{"compact", "escape", "edit", "change-tab", "late-result"} {
		t.Run(mode, func(t *testing.T) {
			h, ed, _, other, _ := codeCloseFixture(t)
			const file = "tests/scenarios/reward.scenario.json"
			if err := document.WriteAtomic(ed.Docs.Abs(file), []byte("{}")); err != nil {
				t.Fatal(err)
			}
			doc, err := ed.Docs.OpenScript(file)
			if err != nil {
				t.Fatal(err)
			}
			p := h.show(doc)
			h.active = p
			h.debug.session = new(debugger.Session)
			h.d.Tests = new(context.TestRun)
			var worker, main func()
			h.d.Submit = func(f func()) { worker = f }
			h.d.OnMain = func(f func()) { main = f }
			h.d.Recordings = func(id string, sum [32]byte) ([]scenario.SavedRecording, error) {
				if id != "reward" || sum != p.documentHash() {
					t.Fatal(id)
				}
				return []scenario.SavedRecording{{Ref: scenario.RecordingRef{Name: "first", Digest: "aaaa"}}, {Ref: scenario.RecordingRef{Name: "second", Digest: "bbbb"}}}, nil
			}
			var ran []context.TestRequest
			h.d.RunTests = func(v context.TestRequest) error { ran = append(ran, v); return nil }
			if err := ed.Commands.Register(h.recordingCommand()); err != nil {
				t.Fatal(err)
			}
			ui := core.New(text.NewFont(14, 1, 18, 14))
			ui.Theme = theme.Light()
			in := new(input.State)
			frame := func() {
				ui.Begin(in, mathx.Vec2{X: 280, Y: 160}, 1)
				p.resetToolPopups(ui)
				p.toolsHeader(ui, mathx.Rect{W: 72, H: 24}, 72)
				ui.End()
				in.BeginFrame()
			}
			key := func(k input.Scancode) {
				in.ApplyKeyDown(k, 0, 0, false)
				frame()
				in.ApplyKeyUp(k, 0, 0)
				frame()
			}
			if err := ed.Commands.Run(CommandDebugRecording); err != nil {
				t.Fatal(err)
			}
			key(input.KeyEnter)
			worker()
			frame()
			if !ui.AnyPopup() || len(ran) > 0 {
				t.Fatal("opening key submitted the request")
			}
			switch mode {
			case "escape":
				key(input.KeyEscape)
			case "edit":
				doc.Code.Replace(1, 0, " ")
			case "change-tab":
				h.active = other
			case "late-result":
				p.resync()
			}
			main()
			frame()
			if mode != "compact" {
				frame()
				if p.tests.recordings != nil || ui.AnyPopup() || len(ran) > 0 {
					t.Fatal("stale picker", mode)
				}
				return
			}
			in.ApplyText([]byte("bbbb"))
			frame()
			key(input.KeyEnter)
			if len(ran) != 1 || !ran[0].Debug || ran[0].File != file || ran[0].Recording.Name != "second" || doc.Dirty() {
				t.Fatal(ran)
			}
		})
	}
}

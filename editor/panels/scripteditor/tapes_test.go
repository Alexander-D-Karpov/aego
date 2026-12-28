package scripteditor

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

type testTapeHost struct {
	position context.PlayPosition
	opened   string
	busy     bool
	trace    bool
}

func (h *testTapeHost) PlayCoverage() (context.PlayCoverage, error) {
	return context.PlayCoverage{Frame: 190, Start: 121, Tick: 70, HasTrace: true, CanRecord: true, Owners: []engine.SnapshotOwner{{ID: "service/logic", HasHash: true, CodecVersion: 2}, {ID: "service/other"}}}, nil
}
func (h *testTapeHost) TracePlayTicks() bool              { return h.trace }
func (h *testTapeHost) TogglePlayTrace() error            { h.trace = !h.trace; return nil }
func (h *testTapeHost) CanOpenTape() bool                 { return !h.busy }
func (*testTapeHost) CanSaveTape() bool                   { return false }
func (*testTapeHost) SavePrivateTape() error              { panic("save disabled") }
func (h *testTapeHost) OpenPrivateTape(name string) error { h.opened = name; return nil }
func (*testTapeHost) PrivateTapes() ([]context.PlayTape, error) {
	return []context.PlayTape{{Name: "aaaa.aeplay", Saved: "10:22"}, {Name: "bbbb.aeplay", Saved: "10:36"}}, nil
}

func TestCodeTapePicker(t *testing.T) {
	for _, mode := range []string{"code", "compact", "changed", "busy"} {
		t.Run(mode, func(t *testing.T) {
			h, ed, _, p, _ := codeCloseFixture(t)
			h.d.Now = func() float64 { return 0 }
			host := new(testTapeHost)
			h.d.Tapes = host
			h.active = p
			for _, desc := range h.tapeCommands() {
				if err := ed.Commands.Register(desc); err != nil {
					t.Fatal(err)
				}
			}
			ui := core.New(text.NewFont(14, 1, 18, 14))
			in := new(input.State)
			bar := mathx.Rect{W: 190, H: 24}
			if mode == "compact" {
				bar.W = 68
				ui.Theme = theme.Light()
			}
			frame := func() {
				ui.Begin(in, mathx.Vec2{X: 280, Y: 160}, 1)
				p.resetToolPopups(ui)
				p.toolsHeader(ui, bar, bar.W)
				ui.End()
				in.BeginFrame()
			}
			enter := func() {
				in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
				frame()
				in.ApplyKeyUp(input.KeyEnter, 0, 0)
				frame()
			}
			if err := ed.Commands.Run(CommandPlayCoverage); err != nil {
				t.Fatal(err)
			}
			drainCodeClose(t, h)
			report := h.panels[playCoveragePreview]
			if report == nil || !report.doc.ReadOnly || report.Icon() != "panel.history" || !previewPath(report.doc.Path) {
				t.Fatal("missing coverage")
			}
			for _, want := range []string{"121", "69", "service/logic", "v2", "service/other"} {
				if !strings.Contains(string(report.doc.Code.Bytes()), want) {
					t.Fatal("missing", want)
				}
			}
			h.active = p
			if err := ed.Commands.Run(CommandOpenTape); err != nil {
				t.Fatal(err)
			}
			enter()
			frame()
			if !ui.PopupOpen(core.IDSeq(p.fid, 857)) {
				t.Fatal("search closed by command key")
			}
			in.ApplyText([]byte("bbbb"))
			frame()
			enter()
			if ui.AnyPopup() || len(h.queue) == 0 || host.opened != "" {
				t.Fatal("picker must defer opening")
			}
			want := "bbbb.aeplay"
			switch mode {
			case "changed":
				p.resync()
				want = ""
			case "busy":
				host.busy = true
				want = ""
			}
			drainCodeClose(t, h)
			if host.opened != want {
				t.Fatal("wrong recording", host.opened)
			}
			if mode == "changed" || mode == "busy" {
				return
			}
			if err := ed.Commands.RunFromSearch(CommandPlayPosition); err != nil {
				t.Fatal(err)
			}
			enter()
			frame()
			in.ApplyText([]byte("t7"))
			frame()
			in.ApplyKeyDown(input.KeyDown, 0, 0, false)
			frame()
			in.ApplyKeyUp(input.KeyDown, 0, 0)
			frame()
			enter()
			drainCodeClose(t, h)
			if host.position.Frame != 77 || host.position.Visit != 3 {
				t.Fatal("wrong scene visit", host.position)
			}

		})
	}
}

func (h *testTapeHost) PlayRevision() uint64 { return 1 }
func (h *testTapeHost) ComparePrivateTape(string, uint64) (context.PlayComparison, error) {
	return context.PlayComparison{}, nil
}
func (h *testTapeHost) CanInspectPlay() bool { return !h.busy }
func (h *testTapeHost) CanBrowsePlay() bool  { return !h.busy }
func (h *testTapeHost) PlayPositions(q string) []context.PlayPosition {
	if q == "t7" {
		return []context.PlayPosition{{Visit: 1, Frame: 7, Tick: 7}, {Visit: 3, Frame: 77, Tick: 7}}
	}
	return nil
}
func (h *testTapeHost) GoToPlay(v context.PlayPosition) error { h.position = v; return nil }

func TestCodePlayDiff(t *testing.T) {
	h, _, doc, _, _ := codeCloseFixture(t)
	h.d.Now = func() float64 { return 0 }
	h.d.Tapes = new(testTapeHost)
	v := context.PlayComparison{Frame: 137, Position: context.PlayPosition{Visit: 1, Frame: 137, Revision: 1}, Sections: []context.PlaySection{
		{Kind: "owner", ID: "test.clock", WasPresent: true, Present: true, WasCovered: true, Covered: true, After: [32]byte{255}},
		{Kind: "owner", ID: "editor", Present: true},
	}}
	h.showPlayComparison("abc.aeplay", v)
	drainCodeClose(t, h)
	p := h.panels[playDiffPreview]
	if p == nil || !p.doc.ReadOnly || p.Icon() != "panel.diff" || p.doc == doc || h.playDifference != v.Position {
		t.Fatal("missing snapshot")
	}
	for _, label := range []string{"#137", "- owner test.clock  00", "+ owner test.clock  ff", "+ owner editor"} {
		if !strings.Contains(string(p.doc.Code.Bytes()), label) {
			t.Fatal(label)
		}
	}
	h.showPlayComparison("abc.aeplay", context.PlayComparison{Frame: -1, FinalMatch: true, CheckedTicks: 137, TickDifference: &context.PlayTickDifference{Frame: 69, Visit: 2, Tick: 137, Sections: []context.PlaySection{{Kind: "rng", WasPresent: true, Present: true, WasCovered: true, Covered: true, After: [32]byte{42}}}}, Position: context.PlayPosition{Frame: 69, Visit: 2, Revision: 1}})
	drainCodeClose(t, h)
	text := string(p.doc.Code.Bytes())
	if !strings.Contains(text, "#69 · t137") || !strings.Contains(text, "+ rng  2a") || h.playDifference.Frame != 69 {
		t.Fatal("missing change inside frame", text)
	}
	h.showPlayComparison("abc.aeplay", context.PlayComparison{Frame: -1, FinalMatch: true})
	drainCodeClose(t, h)
	if h.panels[playDiffPreview] != p || p.doc.Code.CanUndo() || strings.Contains(string(p.doc.Code.Bytes()), "test.clock") || h.playDifference.Visit != 0 {
		t.Fatal("stale comparison")
	}
}

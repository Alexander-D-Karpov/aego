package crashes

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

type target struct {
	opened []context.Location
}

func (n *target) Open(l context.Location) { n.opened = append(n.opened, l) }

func TestCrashSourceAndPreview(t *testing.T) {
	lang := i18n.Default()
	initial := lang.Language()
	defer lang.SetLanguage(initial)
	for _, locale := range []string{"ru", "en"} {
		lang.SetLanguage(locale)
		for _, style := range []theme.Theme{theme.Editor(), theme.Light()} {
			ui := core.New(text.NewFont(14, 1, 18, 14))
			ui.Theme = style
			in := new(input.State)
			n := new(target)
			p := New(t.TempDir(), n)
			p.at = 0
			hash := [32]byte{1}
			p.list = []state.CrashReport{{Dir: "one", Kind: "script", Repetitions: 1, Frames: []state.CrashFrame{
				{Path: "scripts/hero.aes", Line: 2, Column: 3, Source: hash},
				{Path: "scripts/next.aes", Line: 5, Column: 8},
			}}}
			h := style.RowHeight
			area := mathx.Rect{W: 270, H: 180}
			frame := func() {
				ui.Begin(in, mathx.Vec2{X: area.W, Y: area.H}, 1)
				ui.PushCursor(core.Cursor{W: area.W, RowH: h})
				p.Draw(&services.Frame{UI: ui, Now: 1}, area)
				ui.PopCursor()
				ui.End()
				in.BeginFrame()
			}
			click := func(x, y float32) {
				in.ApplyMouseMove(mathx.Vec2{X: x, Y: y}, mathx.Vec2{})
				in.ApplyMouseDown(mathx.Vec2{X: x, Y: y}, input.MouseLeft)
				frame()
				in.ApplyMouseUp(mathx.Vec2{X: x, Y: y}, input.MouseLeft)
				frame()
			}
			frame()
			p.SourceMatches = func(string, [32]byte) bool { return false }
			click(32, 1.5*h)
			if len(n.opened) != 0 {
				t.Fatal("opened stale source")
			}
			p.SourceMatches = func(file string, got [32]byte) bool { return got == hash && file == "scripts/hero.aes" }
			click(32, 1.5*h)
			if len(n.opened) != 1 || n.opened[0] != context.At("scripts/hero.aes", 2, 3) {
				t.Fatal(n.opened)
			}
			click(area.W-h/2, 1.5*h)
			frame()
			click(32, 2.5*h)
			if len(n.opened) != 2 || n.opened[1] != context.At("scripts/next.aes", 5, 8) {
				t.Fatal(n.opened)
			}
			click(area.W-h/2, h/2)
			if _, err := os.Stat(filepath.Join(p.root, ".aego")); !os.IsNotExist(err) || p.preview.Size() == 0 {
				t.Fatal("preview has side effects", err)
			}
			click(area.W-h/2, h/2)
			if files, err := os.ReadDir(filepath.Join(p.root, ".aego/diagnostics")); err != nil || len(files) != 1 {
				t.Fatal(files, err)
			}
		}
	}
}

func TestMetricsPanel(t *testing.T) {
	lang := i18n.Default()
	initial := lang.Language()
	defer lang.SetLanguage(initial)
	for _, locale := range []string{"ru", "en"} {
		lang.SetLanguage(locale)
		for _, style := range []theme.Theme{theme.Editor(), theme.Light()} {
			ui := core.New(text.NewFont(14, 1, 18, 14))
			ui.Theme = style
			in := new(input.State)
			n := new(target)
			p := New(t.TempDir(), n)
			p.at = 0
			p.Metrics = stats.NewDiagnostics("0.16.0-secret", "private/path", nil)
			p.Metrics.Count(stats.Launch)
			h := style.RowHeight
			area := mathx.Rect{W: 270, H: 180}
			frame := func() {
				ui.Begin(in, mathx.Vec2{X: area.W, Y: area.H}, 1)
				ui.PushCursor(core.Cursor{W: area.W, RowH: h})
				p.Draw(&services.Frame{UI: ui, Now: 1}, area)
				ui.PopCursor()
				ui.End()
				in.BeginFrame()
			}
			click := func(x, y float32) {
				in.ApplyMouseMove(mathx.Vec2{X: x, Y: y}, mathx.Vec2{})
				in.ApplyMouseDown(mathx.Vec2{X: x, Y: y}, input.MouseLeft)
				frame()
				in.ApplyMouseUp(mathx.Vec2{X: x, Y: y}, input.MouseLeft)
				frame()
			}
			frame()
			click(64, h/2)
			if !p.metricsView {
				t.Fatal("counters unreachable without a crash")
			}
			click(area.W-h/2, h/2)
			names, _ := filepath.Glob(filepath.Join(p.root, ".aego", "diagnostics", "metrics-*.json"))
			if len(names) != 1 {
				t.Fatal(names)
			}
			data, err := os.ReadFile(names[0])
			if err != nil || bytes.Contains(data, []byte("private")) || bytes.Contains(data, []byte("secret")) || !bytes.Contains(data, []byte("launch")) {
				t.Fatal(string(data), err)
			}
			click(area.W-2.5*h-4, h/2)
			if _, st := p.Metrics.Snapshot(); st.Enabled {
				t.Fatal("disable")
			}
			click(area.W-1.5*h-2, h/2)
			if s, _ := p.Metrics.Snapshot(); len(s.Rows) != 0 {
				t.Fatal("clear")
			}
			click(h/2, h/2)
			if p.metricsView {
				t.Fatal("back")
			}
		}
	}
}

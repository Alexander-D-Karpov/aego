package crashes

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"weak"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/tests/fixture"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

type target struct {
	opened []context.Location
}

func (n *target) Open(l context.Location) { n.opened = append(n.opened, l) }

type panelView struct {
	now   float64
	area  mathx.Rect
	frame func()
	click func(float32, float32)
}

func newView(p *Panel, style theme.Theme) *panelView {
	ui := core.New(text.NewFont(14, 1, 18, 14))
	ui.Theme = style
	in := new(input.State)
	h := style.RowHeight
	area := mathx.Rect{W: 270, H: 180}
	view := &panelView{now: 1, area: area}
	view.frame = func() {
		ui.Begin(in, mathx.Vec2{X: area.W, Y: area.H}, 1)
		ui.PushCursor(core.Cursor{W: area.W, RowH: h})
		p.Draw(&services.Frame{UI: ui, Now: view.now}, area)
		ui.PopCursor()
		ui.End()
		in.BeginFrame()
	}
	view.click = func(x, y float32) {
		in.ApplyMouseMove(mathx.Vec2{X: x, Y: y}, mathx.Vec2{})
		in.ApplyMouseDown(mathx.Vec2{X: x, Y: y}, input.MouseLeft)
		view.frame()
		in.ApplyMouseUp(mathx.Vec2{X: x, Y: y}, input.MouseLeft)
		view.frame()
	}
	return view
}

func TestCrashSourceAndPreview(t *testing.T) {
	lang := i18n.Default()
	initial := lang.Language()
	defer lang.SetLanguage(initial)
	for _, locale := range []string{"ru", "en"} {
		lang.SetLanguage(locale)
		for _, style := range []theme.Theme{theme.Editor(), theme.Light()} {
			n := new(target)
			p := New(t.TempDir(), n)
			p.at = 0
			hash := [32]byte{1}
			p.list = []state.CrashReport{{Dir: "one", Kind: "script", Repetitions: 1, Frames: []state.CrashFrame{
				{Path: "scripts/hero.aes", Line: 2, Column: 3, Source: hash},
				{Path: "scripts/next.aes", Line: 5, Column: 8},
			}}}
			view := newView(p, style)
			h, area := style.RowHeight, view.area
			frame, click := view.frame, view.click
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
			n := new(target)
			p := New(t.TempDir(), n)
			p.at = 0
			p.Metrics = stats.NewDiagnostics("0.16.0-secret", "private/path", nil)
			p.Metrics.Count(stats.Launch)
			view := newView(p, style)
			h, area := style.RowHeight, view.area
			frame, click := view.frame, view.click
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

func TestRepeatedReportPreview(t *testing.T) {
	p := New(t.TempDir(), new(target))
	dir := filepath.Join(p.root, ".aego", "crash", "example")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{
		"info.aetext":  `crash { kind="fault" engine="0.15.1" where="test" }`,
		"script.stack": "scripts/hero.aes:2 Update\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	style := theme.Editor()
	v := newView(p, style)
	h := style.RowHeight
	right := v.area.W - h/2
	v.frame()
	var old []weak.Pointer[state.CrashReport]
	fixture.SampleLifetime(t, 0)
	for i := 1; i <= 100; i++ {
		v.click(right, 1.5*h)
		if p.details == nil || p.details.Path != "scripts/hero.aes" {
			t.Fatal("failed to open report", i)
		}
		old = append(old, weak.Make(p.details))
		v.click(right, h/2)
		if p.preview.Size() == 0 {
			t.Fatal("empty archive preview", i)
		}
		v.click(h/2, h/2)
		if p.preview.Size() != 0 || p.details == nil {
			t.Fatal("preview still open or skipped details", i)
		}
		v.click(h/2, h/2)
		v.now += 3
		v.frame()
		if p.details != nil || p.pending != nil || len(p.list) != 1 {
			t.Fatal("did not return to the report list", i)
		}
		if i%25 == 0 {
			fixture.SampleLifetime(t, i)
			for _, r := range old {
				if r.Value() != nil {
					t.Fatal("retained old report after refresh", i)
				}
			}
			clear(old)
			old = old[:0]
		}
	}
	if _, err := os.Stat(filepath.Join(p.root, ".aego", "diagnostics")); !os.IsNotExist(err) {
		t.Fatal("preview wrote to disk", err)
	}
}

//go:build aego_gltest && linux && cgo && !aego_nonative

package edit

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/editor/panels/watch"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/ui/theme"
)

func TestScriptToolbarNative(t *testing.T) {
	editorProfiles(t, testScriptToolbar)
}

func editorProfiles(t *testing.T, check func(*testing.T, string, theme.Mode, float32, string)) {
	for _, lang := range []string{"en", "ru"} {
		for _, palette := range []theme.Mode{theme.ModeDark, theme.ModeLight, theme.ModeContrast} {
			for _, density := range []float32{1, 1.5, 2} {
				name := fmt.Sprintf("%s-%s-%03d", lang, strings.ToLower(palette.String()), int(density*100))
				t.Run(name, func(t *testing.T) {
					check(t, lang, palette, density, name)
				})
			}
		}
	}
}

func openCodeProfile(t *testing.T, lang string, palette theme.Mode, density float32) *Session {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	t.Setenv("AEGO_LANG", lang)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	cfg := Config{Hidden: true, NoWatch: true, Width: 1280, Height: 820, Logger: log.Nop()}
	s, err := Open(platformerAuthoringProject(t), cfg, platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.App.SetDensity(density)
	interopStep(t, s)
	ctx := s.App.Context()
	if err := ctx.Commands.Run("window.theme." + strings.ToLower(palette.String())); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		interopStep(t, s)
	}
	if ctx.UI.Scale() != density || ctx.UI.Theme != theme.For(palette, false) {
		t.Fatal("wrong scale or theme", ctx.UI.Scale(), s.App.ThemeMode())
	}
	return s
}

func testScriptToolbar(t *testing.T, lang string, palette theme.Mode, density float32, name string) {
	s := openCodeProfile(t, lang, palette, density)
	pc, d := s.App.Play(), s.Scripts.Debugger()
	const file = "scripts/player/player.aes"
	files := s.Workspace.Committed().Sources
	id, ok := files.Lookup(file)
	if !ok {
		t.Fatal(file)
	}
	src := files.Source(id)
	offset := bytes.Index(src, []byte("motionPhase += dt"))
	if offset < 0 {
		t.Fatal("missing update")
	}
	pos := debugger.Position{File: file, Line: 1 + bytes.Count(src[:offset], []byte{10})}
	d.Toggle(pos)
	if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		interopStep(t, s)
		if d.Waiting() {
			break
		}
	}
	for range 4 {
		interopStep(t, s)
	}
	if !d.Waiting() || d.Stopped().Stack[0].Line != pos.Line {
		t.Fatal("no breakpoint")
	}
	shot := func(tag string) {
		if dir := os.Getenv("AEGO_SCRIPT_SHOTS"); dir != "" {
			interopShot(t, s, filepath.Join(dir, name+"-"+tag+".png"))
		}
	}
	shot("01-breakpoint")
	checkDebugLinks(t, s, func(x, y float32) { interopClick(t, s, x, y) }, func() { interopStep(t, s) })
	shot("01-links")
	ctx := s.App.Context()
	ctx.Code.Goto(context.AtOffset(file, offset+4))
	for range 5 {
		interopStep(t, s)
	}
	doc := ctx.Docs.Script(file)
	if ctx.UI.Focus() == 0 || doc.Code.Cursor() != offset+4 {
		t.Fatal("no Code focus", ctx.UI.Focus())
	}
	beforeTick := pc.Ticks()
	if val, err := d.Watch(d.Stopped().ID, d.Selected, "self.motionPhase"); err != nil || val != "0" {
		t.Fatal(val, err)
	}
	interopKey(t, s, input.KeyQ, true)
	shot("cursor")
	interopKey(t, s, input.KeyEscape, false)
	interopKey(t, s, input.KeyF8, true)
	ctx.Code.Goto(context.AtOffset(file, offset+4))
	for range 3 {
		interopStep(t, s)
	}
	interopKey(t, s, input.KeyF8, true)
	w := s.App.Workspace()
	panel, ok := w.Panel(watch.ID)
	if !ok || !w.Visible(watch.ID) {
		t.Fatal("Watch not opened")
	}
	if expr := panel.(*watch.Panel).Exprs(); len(expr) != 1 || expr[0] != "$self.motionPhase" {
		t.Fatal(expr)
	}
	if !d.Waiting() || beforeTick != pc.Ticks() || doc.Dirty() {
		t.Fatal("inspection advanced simulation or edited script")
	}
	shot("watch")
	if _, shown := s.App.Workspace().Tree.PanelRect(scripteditor.PanelID(file)); !shown {
		t.Fatal("source not shown")
	}
	bh := theme.Editor().BarHeight
	bw := bh - 4
	left := (float32(s.Engine.Metrics().LogicalW)-(5*bw+9+8))/2 + 4
	click := func(n float32) {
		interopClick(t, s, left+(n+0.5)*bw, bh*1.5)
		for range 2 {
			interopStep(t, s)
		}
	}
	before := pc.Ticks()
	click(1)
	if !d.Waiting() || d.Stopped().Stack[0].Line != pos.Line+1 || pc.Ticks() != before {
		t.Fatal("step over", d.Waiting(), pc.Ticks(), before)
	}
	shot("02-over")
	interopKey(t, s, input.KeyF10, false)
	if !d.Waiting() {
		t.Fatal("F10")
	}
	shot("03-keys")
	d.Toggle(pos)
	click(0)
	if d.Waiting() || pc.ScriptStopped() {
		t.Fatal("continue")
	}
	shot("04-continue")
	pc.Stop()
}

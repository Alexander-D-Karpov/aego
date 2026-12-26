package integration

import (
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/project"
)

func TestDialogueYard(t *testing.T) {
	root := copyExample(t, "last-signal")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	app, err := run.Open(p, run.Config{Headless: true, NoProfile: true, FrameTime: 1.0 / 60, Seed: 42, Logger: log.Nop(), ScenePath: filepath.Join(root, "scenes", "yard.aescene")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	h := gameui.Of(app.Engine.MainWorld())
	cart := app.Scene.Find(app.Scene.Root(), "Relay cart")
	subtitles := app.Scene.Find(app.Scene.Root(), "Yard subtitles")
	step := func(n int) {
		t.Helper()
		for range n {
			if !app.Engine.Step(app.Driver()) || len(app.Scripts.Faults()) > 0 {
				t.Fatal(app.Engine.Err(), app.Scripts.Faults())
			}
		}
	}
	step(3)
	h.EnableCaptions(true, true)
	if err := h.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	start := app.Scene.WorldPosition(cart)
	app.Engine.Platform().(*headless.Platform).Push(platform.Event{Kind: platform.EvKeyDown, Key: input.KeyEvent{Scan: input.KeyRight}})
	step(30)
	x := app.Scene.WorldPosition(cart).X
	if x < start.X+2 || x > start.X+4 {
		t.Fatal("movement blocked", start.X, x)
	}
	check := func(speech, report string) {
		t.Helper()
		panel := h.Elements(subtitles)
		if len(panel) != 2 || !panel[1].Visible || panel[1].Interactive || !strings.Contains(panel[1].Text, report) {
			t.Fatalf("subtitle %q = %+v", report, panel)
		}
		for _, e := range h.Elements(cart) {
			if e.Role == "notice" && e.Open && !e.Interactive && e.Text == speech {
				return
			}
		}
		t.Fatalf("world notice %q missing", speech)
	}
	check("Are you receiving me?", "The eastern relay is online.")
	if err := h.SetLanguage("ru"); err != nil {
		t.Fatal(err)
	}
	step(3)
	check("Вы меня слышите?", "Восточный узел снова в сети.")
	step(355)
	for _, e := range h.Elements(cart) {
		if e.Role == "notice" && e.Open {
			t.Fatal("notice remained open")
		}
	}
	if h.Elements(subtitles)[1].Visible {
		t.Fatal("expired caption is still visible")
	}
}

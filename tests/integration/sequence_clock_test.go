package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/modules/settings"
	raw "go.akarpov.ru/aego/platform/input"
)

func TestSequenceClocks(t *testing.T) {
	for _, fps := range []int{30, 60, 144} {
		for _, domain := range []string{"game", "unscaled"} {
			t.Run(fmt.Sprintf("%s/%d", domain, fps), func(t *testing.T) {
				isolatedReadingProfile(t)
				root := copyExample(t, "last-signal")
				movie := fmt.Sprintf(`sequence version=1 {
 duration=2116800000 fps=60 clock="%s"
 marker id="end" {at=2116800000 kind="signal" target="end"}
}`, domain)
				if err := os.WriteFile(filepath.Join(root, "assets", "airlock.aesequence"), []byte(movie), 0644); err != nil {
					t.Fatal(err)
				}
				app := openAtFrameRate(t, root, fps)
				if !app.Engine.Step(app.Driver()) {
					t.Fatal(app.Engine.Err())
				}
				world := app.Engine.MainWorld()
				tm := world.Time
				owner := app.Scene.Find(app.Scene.Root(), "Camera")
				s := narrative.Of(world)
				asset, err := ids.ParseAssetID("15e10000000000000000000000000001")
				if err != nil {
					t.Fatal(err)
				}
				id, err := s.PlaySequence(owner, asset, "clock", "one", nil)
				if err != nil {
					t.Fatal(err)
				}
				cursor := func() media.Tick {
					t.Helper()
					st, ok := s.SequenceState(owner, id)
					if !ok || st.Phase != sequence.Playing || len(app.Scripts.Faults()) > 0 {
						t.Fatal(st, ok, app.Scripts.Faults())
					}
					return st.Cursor
				}
				var want media.Tick
				const tick = media.Second / 60
				check := func(label string, n int, dt float64, display media.Tick, freeze bool) {
					t.Helper()
					before := tm.Tick()
					for range n {
						app.Engine.TickWorld(world, engine.ScopePlay, dt)
					}
					elapsed := tm.Tick() - before
					if freeze && elapsed != 0 {
						t.Fatal(label, "unexpected simulation", elapsed)
					}
					if domain == "game" {
						want += media.Tick(elapsed) * tick
					} else {
						want += display
					}
					if got := cursor(); got != want {
						t.Fatalf("%s actual %d expected %d, ticks %d", label, got, want, elapsed)
					}
				}
				dt := 1 / float64(fps)
				for _, scale := range []float64{0, .25, 1, 2, clock.MaxScale} {
					tm.SetScale(scale)
					check(fmt.Sprint("scale ", scale), fps, dt, media.Second, scale == 0)
				}
				tm.SetScale(1)
				menu := tm.AcquirePause()
				check("menu", fps, dt, media.Second, true)
				bindings := settings.Of(world)
				tickAtMenu := tm.Tick()
				exampleKey(app, raw.KeyF10)
				if !bindings.Opened() || tm.PauseCount() != 2 {
					t.Fatal("F10 did not add its own pause", tm.PauseCount())
				}
				checkSettings := func(label string) {
					t.Helper()
					n, err := (media.Rate{Num: uint32(fps), Den: 1}).At(2)
					if err != nil {
						t.Fatal(err)
					}
					check(label, 0, dt, n, true)
					if tm.Tick() != tickAtMenu {
						t.Fatal("simulated during settings", label)
					}
				}
				checkSettings("show bindings")
				exampleKey(app, raw.KeyF10)
				if bindings.Opened() || tm.PauseCount() != 1 {
					t.Fatal("F10 released menu pause", tm.PauseCount())
				}
				checkSettings("close bindings")
				tm.SetPaused(true)
				settings := tm.AcquirePause()
				if !tm.ReleasePause(menu) || !tm.ReleasePause(settings) {
					t.Fatal("pause ownership")
				}
				check("manual", 4, dt, 0, true)
				tm.StepFixed()
				before := tm.Tick()
				check("step", 1, dt, tick, false)
				if tm.Tick() != before+1 || !tm.Paused() {
					t.Fatal("step escaped pause")
				}
				check("still paused", 5, dt, 0, true)
				tm.SetPaused(false)
				tm.SetBarrier(true)
				check("barrier", 4, dt, 0, true)
				tm.SetBarrier(false)
				if !s.ControlSequence(owner, id, 0, "pause", "") {
					t.Fatal("pause")
				}
				beforeCursor := cursor()
				app.Engine.TickWorld(world, engine.ScopePlay, dt)
				if cursor() != beforeCursor || !s.ControlSequence(owner, id, 0, "resume", "") {
					t.Fatal("sequence pause")
				}
				check("hidden", 1, 30, media.Second/10, false)
				if tm.ExecutedSteps() > tm.Config().MaxFixedSteps {
					t.Fatal("overrun")
				}
				check("resume", fps, dt, media.Second, false)
			})
		}
	}
}

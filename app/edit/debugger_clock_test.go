package edit

import (
	"bytes"
	"testing"

	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
)

func TestCodeFixedStep(t *testing.T) {
	old := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(old) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			t.Run(lang+"/"+mode, func(t *testing.T) {
				t.Setenv("AEGO_LANG", lang)
				s, err := Open(platformerAuthoringProject(t), headless(), platformerAuthoringModule{})
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				s.Step()
				pc, d := s.App.Play(), s.Scripts.Debugger()
				if err := pc.StartProject(); err != nil {
					t.Fatal(err)
				}
				for range 5 {
					pc.Tick(1.0 / 60)
				}
				ctx := s.App.Context()
				run := func(id string, key input.Scancode) {
					t.Helper()
					if !ctx.Commands.Enabled(id) {
						t.Fatal("disabled", id)
					}
					if mode == "input" {
						codeTestInput(s).key(key, 0)
					} else if err := ctx.Commands.Run(id); err != nil {
						t.Fatal(err)
					}
				}
				run(command.PlayPause, input.KeyF6)
				if pc.State() != play.Paused || !pc.Held() || !pc.World().Time.Paused() {
					t.Fatal("pause", pc.State())
				}
				held := pc.Ticks()
				for range 3 {
					pc.Tick(30)
					if !s.Step() {
						t.Fatal("UI closed")
					}
				}
				if pc.Ticks() != held {
					t.Fatal("ticks under editor pause")
				}
				run(command.PlayStepFixed, input.KeyF7)
				pc.Tick(1.0 / 60)
				if pc.Ticks() != held+1 || !pc.Held() {
					t.Fatalf("fixed step %d -> %d held %v", held, pc.Ticks(), pc.Held())
				}
				const file = "scripts/player/player.aes"
				files := s.Workspace.Committed().Sources
				id, ok := files.Lookup(file)
				if !ok {
					t.Fatal(file)
				}
				src := files.Source(id)
				offset := bytes.Index(src, []byte("watching := briefing()"))
				if offset < 0 {
					t.Fatal("missing player fixed step")
				}
				pos := debugger.Position{File: file, Line: 1 + bytes.Count(src[:offset], []byte{10})}
				d.Toggle(pos)
				run(command.PlayStepFixed, input.KeyF7)
				for range 4 {
					pc.Tick(1.0 / 60)
					s.Step()
					if d.Waiting() {
						break
					}
				}
				st := d.Stopped()
				if st == nil || st.Stack[0].Line != pos.Line {
					t.Fatal("no fixed stop", st, pos, d.Points)
				}
				ticks, frames, now := pc.Ticks(), pc.Frames(), pc.World().Time.Monotonic()
				if st.Time == nil || st.Time.Tick != held+2 || st.Time.Tick != ticks || st.Time.Updates != pc.World().Time.Updates() {
					t.Fatal("stale stop during fixed step", st.Time, held, ticks)
				}
				for _, id := range []string{command.PlayPause, command.PlayStepFixed, command.PlayStep, command.PlayScalePrefix + "0", "play.forward"} {
					if ctx.Commands.Enabled(id) {
						t.Fatal("game command available during VM stop", id)
					}
				}
				if mode == "input" {
					codeTestInput(s).key(input.KeyF6, 0)
					codeTestInput(s).key(input.KeyF7, 0)
				}
				for range 6 {
					pc.Tick(30)
					if !s.Step() {
						t.Fatal("UI closed")
					}
				}
				if ctx.Docs.Script(file) == nil || !ctx.Commands.Enabled("code.over") || st != d.Stopped() || ticks != pc.Ticks() || frames != pc.Frames() || now != pc.World().Time.Monotonic() {
					t.Fatal("world or UI during stop")
				}
				d.Toggle(pos)
				run("code.continue", input.KeyF5)
				pc.Tick(30)
				if pc.ScriptStopped() || !pc.Held() || pc.Ticks() != held+2 || pc.World().Time.Monotonic() != now {
					t.Fatal("script resume", pc.Held(), pc.Ticks(), held, pc.World().Time.Monotonic()-now, d.Stopped())
				}
				if _, err := d.Watch(st.ID, 0, "dt"); err == nil {
					t.Fatal("late watch")
				}
				run(command.PlayPause, input.KeyF6)
				first := pc.Ticks()
				pc.Tick(1.0 / 60)
				if pc.State() != play.Playing || pc.Ticks() != first+1 {
					t.Fatal("game resume", first, pc.Ticks(), pc.State(), pc.Held(), pc.World().Time.Paused(), pc.World().Time.Scale(), pc.World().Time.Barrier(), pc.Frames(), pc.World().Time.Alpha(), ctx.Commands.Enabled(command.PlayPause))
				}
				pc.Stop()
			})
		}
	}
}

package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform"
	headlessplatform "go.akarpov.ru/aego/platform/headless"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
)

type codeInput struct {
	session *Session
	screen  *headlessplatform.Platform
}

func codeTestInput(s *Session) codeInput {
	return codeInput{s, s.Engine.Platform().(*headlessplatform.Platform)}
}

func (c codeInput) key(k input.Scancode, m input.Mods) {
	for _, kind := range []platform.EventKind{platform.EvKeyDown, platform.EvKeyUp} {
		if kind == platform.EvKeyUp {
			m = 0
		}
		c.screen.Push(platform.Event{Kind: kind, Key: input.KeyEvent{Scan: k, Mods: m}})
		c.session.Step()
	}
}

func (c codeInput) text(text string) {
	ev := platform.Event{Kind: platform.EvTextInput}
	ev.SetText(text)
	c.screen.Push(ev)
	c.session.Step()
}

func TestCodeRunToCursor(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"driver", "input"} {
			for _, tc := range []string{"cursor", "cancelled", "interrupted"} {
				t.Run(lang+"/"+mode+"/"+tc, func(t *testing.T) {
					testCodeCursor(t, lang, mode, tc)
				})
			}
		}
	}
}

func testCodeCursor(t *testing.T, lang, mode, tc string) {
	t.Setenv("AEGO_LANG", lang)
	p := platformerAuthoringProject(t)
	const file = "scripts/player/player.aes"
	path := filepath.Join(p.Root, file)
	base, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := bytes.Replace(base, []byte("func Update(dt float) {"), []byte("var visits int\n\tfunc Update(dt float) {\n\t\tvisits++\n\t\tif visits == 1 {\n\t\t\tvisits = 1\n\t\t}\n\t\tif visits == 10 {\n\t\t\tvisits = 10\n\t\t}"), 1)
	pos := func(needle string) debugger.Position {
		i := bytes.Index(src, []byte(needle))
		if i < 0 {
			t.Fatal(needle)
		}
		return debugger.Position{File: file, Line: bytes.Count(src[:i], []byte("\n")) + 1}
	}
	start, target, extra := pos("visits = 1\n"), pos("visits = 10"), pos("motionPhase += dt")
	if err := os.WriteFile(path, src, 0644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	ctx := s.App.Context()
	doc, err := ctx.Docs.Open("scenes/main.aescene")
	if err != nil {
		t.Fatal(err)
	}
	s.Step()
	pc, d := s.App.Play(), s.Scripts.Debugger()
	d.Toggle(start)
	if tc == "interrupted" {
		d.Toggle(extra)
	}
	n := len(d.Points)
	if err := pc.Start(doc); err != nil {
		t.Fatal(err)
	}
	for range 16 {
		pc.Tick(1.0 / 60)
		if d.Waiting() {
			break
		}
	}
	st := d.Stopped()
	if st == nil || st.Stack[0].Line != start.Line || st.Reason != "breakpoint" {
		t.Fatal("initial stop", d.Points, s.App.ConsoleMessages())
	}
	s.Step()
	s.Step()
	code := ctx.Docs.Script(file).Code
	key := codeTestInput(s).key
	cmd, ok := ctx.Commands.Get("code.run_to_cursor")
	label := "Run to Cursor"
	if lang == i18n.Russian {
		label = "Выполнить до курсора"
	}
	if !ok || cmd.Title() != label || !ctx.Commands.Enabled(cmd.ID) {
		t.Fatal("command", cmd.Title())
	}
	if mode == "input" {
		for range target.Line - start.Line {
			key(input.KeyDown, 0)
		}
		key(input.KeyEnd, 0)
		if l := code.Line(code.Cursor()) + 1; l != target.Line {
			t.Fatal("arrow keys did not move the caret", l)
		}
		key(input.KeyF10, input.PrimaryMod())
	} else if err := d.Resume(st.ID, debugger.ToCursor, 0, target); err != nil {
		t.Fatal(err)
	}
	tick := func() { pc.Tick(1.0 / 60) }
	tick()
	const cancel = "code.cancel_step"
	if tc != "interrupted" {
		if d.Waiting() || d.PendingStep() != file+":"+strconv.Itoa(target.Line) || !ctx.Commands.Enabled(cancel) {
			t.Fatal("cursor disappeared before update 10", d.PendingStep(), d.Stopped())
		}
		if tc == "cancelled" {
			if err := ctx.Commands.Run(cancel); err != nil {
				t.Fatal(err)
			}
		}
	}
	for range 20 {
		if d.Waiting() {
			break
		}
		tick()
	}
	st = d.Stopped()
	if d.PendingStep() != "" || ctx.Commands.Enabled(cancel) || len(d.Points) != n || d.Points[0].Hits != 1 || !d.Points[0].Bound {
		t.Fatal("incorrect cleanup", d.Points, d.PendingStep())
	}
	switch tc {
	case "cancelled":
		if st != nil {
			t.Fatal("unwanted stop", st)
		}
	case "interrupted":
		if st == nil || st.Reason != "breakpoint" || st.Stack[0].Line != extra.Line || d.Points[1].Hits != 1 {
			t.Fatal("unrelated stop", st)
		}
		b := d.Points[1]
		b.Disabled = true
		if err := d.Configure(1, b); err != nil {
			t.Fatal(err)
		}
		if err := d.Resume(st.ID, debugger.Continue, 0, debugger.Position{}); err != nil {
			t.Fatal(err)
		}
		for range 20 {
			tick()
		}
		if d.Stopped() != nil {
			t.Fatal("temporary point survived interruption")
		}
	case "cursor":
		if st == nil || st.Reason != "cursor" || st.Stack[0].Line != target.Line {
			t.Fatal("wrong stop", st)
		}
		if v, err := d.Watch(st.ID, 0, "self.visits"); err != nil || v != "10" {
			t.Fatal(v, err)
		}
	}
	t.Log(lang, mode, cmd.Title(), tc, start.Line, target.Line, len(d.Points))
	pc.Stop()
	if d.Active() || d.PendingStep() != "" {
		t.Fatal("cursor remained active after Stop")
	}
}

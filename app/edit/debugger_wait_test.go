package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
)

func TestCodeCoroutineStep(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			for _, tc := range []struct{ name, expr, reason string }{
				{"time", "wait(0.25)", "wait("},
				{"unscaled", "waitUnscaled(0.25)", "waitUnscaled("},
				{"frame", "frames(6)", "frames("},
				{"fixed", "fixed(6)", "fixed("},
				{"await", "other", "await #"},
			} {
				t.Run(lang+"/"+mode+"/"+tc.name, func(t *testing.T) {
					codeWait(t, lang, mode, tc.expr, tc.reason, "")
				})
			}
		}
	}
}

func TestCodeLostCoroutine(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			for _, action := range []string{"destroy", "change-scene"} {
				t.Run(lang+"/"+mode+"/"+action, func(t *testing.T) {
					codeWait(t, lang, mode, "frames(60)", "frames(", action)
				})
			}
		}
	}
}

func codeWait(t *testing.T, lang, mode, expr, reason, action string) {
	t.Setenv("AEGO_LANG", lang)
	p := platformerAuthoringProject(t)
	const file = "scripts/player/player.aes"
	abs := filepath.Join(p.Root, file)
	base, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	const ready = "func Ready() {"
	test := `func StepChild() coroutine {
        yield frames(6)
    }
    func StepTask() coroutine {
        other := start StepChild()
        yield ` + expr + `
        complete = true
    }
    var complete bool
    func Ready() {
        start StepTask()`
	src := bytes.Replace(base, []byte(ready), []byte(test), 1)
	offset := bytes.Index(src, []byte("other := start StepChild()"))
	if offset < 0 {
		t.Fatal("missing Ready")
	}
	line := bytes.Count(src[:offset], []byte("\n")) + 2
	if err := os.WriteFile(abs, src, 0644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	if got := i18n.Default().Language(); got != lang {
		t.Fatalf("language=%s want %s", got, lang)
	}
	ctx := s.App.Context()
	doc, err := ctx.Docs.Open("scenes/main.aescene")
	if err != nil {
		t.Fatal(err)
	}
	s.Step()
	pc, d := s.App.Play(), s.Scripts.Debugger()
	d.Toggle(debugger.Position{File: file, Line: line})
	for _, cancel := range []bool{false, true} {
		if err := pc.Start(doc); err != nil {
			t.Fatal(err)
		}
		tick := func() { pc.Tick(1.0 / 60) }
		for i := 0; i < 32 && !d.Waiting(); i++ {
			tick()
		}
		st := d.Stopped()
		if st == nil || st.Stack[0].Line != line || st.Stack[0].Coroutine.IsZero() {
			t.Fatal("no coroutine", st, d.Points, s.App.ConsoleMessages())
		}
		s.Step()
		s.Step()
		if action == "links" {
			checkCoroutineLinks(t, s, mode)
			pc.Stop()
			return
		}
		if mode == "input" {
			codeTestInput(s).key(input.KeyF10, 0)
		} else if err := d.Resume(st.ID, debugger.Over, 0, debugger.Position{}); err != nil {
			t.Fatal(err)
		}
		tick()
		s.Step()
		wait := d.Suspended()
		if d.Waiting() || wait == nil || wait.Line != line || wait.File != file || wait.Coroutine != st.Stack[0].Coroutine || !strings.Contains(d.PendingStep(), " · "+reason) {
			t.Fatalf("wrong wait at %d: %q, saved %+v, stop %+v", line, d.PendingStep(), wait, d.Stopped())
		}
		const command = "code.cancel_step"
		cmd, ok := ctx.Commands.Get(command)
		want := "Cancel Script Step"
		if lang == i18n.Russian {
			want = "Отменить шаг скрипта"
		}
		if !ok || !ctx.Commands.Enabled(command) || cmd.Title() != want {
			t.Fatal("cancel unavailable", cmd.Title(), i18n.Default().Language(), i18n.Tr("editor.command.code.cancel_step", "Cancel Script Step"))
		}
		t.Log(lang, mode, expr, wait.File, line, d.PendingStep(), cmd.Title(), cancel)
		if action != "" {
			d.Toggle(debugger.Position{File: file, Line: line})
			checkLostCoroutine(t, s, action, lang, st.ID)
			pc.Stop()
			return
		}
		if cancel {
			if err := ctx.Commands.Run(command); err != nil {
				t.Fatal(err)
			}
			if d.Following() || d.Suspended() != nil || ctx.Commands.Enabled(command) {
				t.Fatal("stale wait after cancel")
			}
		}
		for i := 0; i < 40 && !d.Waiting(); i++ {
			tick()
		}
		next := d.Stopped()
		if cancel {
			if next != nil {
				t.Fatal("cancelled step stopped", next)
			}
		} else if next == nil || next.Reason != "step" || next.Stack[0].Line != line+1 || next.Stack[0].Coroutine != wait.Coroutine {
			t.Fatal("wrong continuation", next)
		}
		pc.Stop()
		if d.Following() || d.Suspended() != nil || d.Waiting() {
			t.Fatal("step retained after Stop")
		}
	}
}

func checkLostCoroutine(t *testing.T, s *Session, action, lang string, old uint64) {
	t.Helper()
	pc, d := s.App.Play(), s.Scripts.Debugger()
	sc := pc.Scene()
	h := sc.Find(sc.Root(), "Player")
	id := sc.ID(h)
	want := "Step ended because the coroutine finished or its owner was removed"
	if lang == i18n.Russian {
		want = "Шаг завершён, так как корутина закончила работу или её владелец удалён"
	}
	if action == "destroy" {
		sc.Destroy(h)
		sc.Flush()
		if next := sc.Create2D(sc.Root(), "Player"); sc.ID(next) == id {
			t.Fatal("reused old identity")
		}
	} else {
		want = "Script step cancelled when the scene changed"
		if lang == i18n.Russian {
			want = "Шаг скрипта отменён при смене сцены"
		}
		for range 35 {
			pc.Tick(1.0 / 60)
		}
		if !d.Following() {
			t.Fatal("lost step before portal")
		}
		sc.SetPosition(h, sc.WorldPosition(sc.Find(sc.Root(), "CavernPortal")))
	}
	for range 12 {
		pc.Tick(1.0 / 60)
		s.Step()
		if !d.CanCancelStep() {
			break
		}
	}
	if action == "change-scene" && (pc.Scene() == nil || sc == pc.Scene() || pc.Scene().Find(pc.Scene().Root(), "CavernTiles").IsZero()) {
		t.Fatal("no portal", d.PendingStep(), sc == pc.Scene(), s.App.ConsoleMessages())
	}
	for range 70 {
		pc.Tick(1.0 / 60)
	}
	if d.Suspended() != nil || d.Following() || d.CanCancelStep() || d.Stopped() != nil || s.App.Context().Commands.Enabled("code.cancel_step") {
		t.Fatal("pending step survived", d.PendingStep(), d.Stopped())
	}
	if err := d.Resume(old, debugger.Continue, 0, debugger.Position{}); err == nil {
		t.Fatal("stale Continue accepted")
	}
	if _, ok := s.Scripts.FrameOwner(old, 0); ok {
		t.Fatal("obsolete owner")
	}
	count := 0
	for _, entry := range s.App.ConsoleMessages() {
		if entry.Text == want {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("wanted one %q, saw %v", want, s.App.ConsoleMessages())
	}
}

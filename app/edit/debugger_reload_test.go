package edit

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
)

func TestCodeReload(t *testing.T) {
	old := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(old) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			t.Run(lang+"/"+mode, func(t *testing.T) { codeReload(t, lang, mode) })
		}
	}
}
func codeReload(t *testing.T, lang, mode string) {
	t.Setenv("AEGO_LANG", lang)
	p := platformerAuthoringProject(t)
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	pc, d, ctx := s.App.Play(), s.Scripts.Debugger(), s.App.Context()
	const file = "scripts/player/player.aes"
	path := filepath.Join(p.Root, file)
	base, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	offset := bytes.Index(base, []byte("motionPhase += dt"))
	if offset < 0 {
		t.Fatal("player update")
	}
	line := 1 + bytes.Count(base[:offset], []byte{10})
	d.Toggle(debugger.Position{File: file, Line: line})
	if err := pc.StartProject(); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if d.Waiting() {
			break
		}
		pc.Tick(1.0 / 60)
	}
	st := d.Stopped()
	if st == nil || st.Stack[0].Line != line {
		t.Fatal("missing breakpoint")
	}
	s.Step()
	s.Step()
	doc := ctx.Docs.Script(file)
	if doc == nil || doc.ReadOnly {
		t.Fatal("expected editable script")
	}
	c := doc.Code
	ui := codeTestInput(s)
	mod := input.PrimaryMod()
	if mode == "input" {
		ui.key(input.KeyHome, mod)
		ui.text("!")
	} else {
		c.Replace(0, 0, "!")
		s.Step()
	}
	if !doc.Dirty() || !bytes.Equal(c.Bytes(), append([]byte("!"), base...)) || st.Stack[0].SourceHash != sha256.Sum256(base) || !ctx.Commands.Enabled("code.loaded_source") {
		t.Fatal("running and edited revisions", doc.Dirty(), string(c.Bytes()[:24]), st.Stack[0].SourceHash, sha256.Sum256(base))
	}
	if err := ctx.Commands.Run("code.loaded_source"); err != nil {
		t.Fatal(err)
	}
	s.Step()
	s.Step()
	if _, ok := s.App.Workspace().Tree.PanelRect(scripteditor.PanelID("aego-preview://running.source")); !ok {
		t.Fatal("running source not open")
	}
	ctx.Code.Goto(context.At(file, 1, 1))
	s.Step()
	s.Step()
	save := func(broken bool) {
		t.Helper()
		if mode == "input" {
			ui.key(input.KeyS, mod)
		} else if err := ctx.Docs.SaveScript(doc); err != nil {
			t.Fatal(err)
		}
		s.Step()
		data, err := os.ReadFile(path)
		if err != nil || doc.Dirty() || !bytes.Equal(data, c.Bytes()) {
			t.Fatal("save", err, doc.Dirty())
		}
		if _, failed := s.Scripts.Status(); failed != broken {
			t.Fatal("compiler state", failed, broken, s.App.ConsoleMessages())
		}
		if d.Stopped() != st || d.Generation != st.Generation {
			t.Fatal("reloaded while stopped")
		}
		if old, err := d.Source(st.ID, 0); err != nil || old != string(base) {
			t.Fatal("source lost", err)
		}
	}
	save(true)
	if mode == "input" {
		ui.key(input.KeyZ, mod)
		ui.key(input.KeyHome, mod)
		ui.key(input.KeyEnter, 0)
	} else {
		c.Replace(0, 1, "\n")
		s.Step()
	}
	if !bytes.Equal(c.Bytes(), append([]byte{10}, base...)) {
		t.Fatalf("fix %q", c.Bytes()[:28])
	}
	save(false)
	firstFix := s.Workspace.Committed().ID
	if mode == "input" {
		ui.key(input.KeyHome, mod)
		ui.key(input.KeyEnter, 0)
	} else {
		c.Replace(0, 0, "\n")
		s.Step()
	}
	save(false)
	next := s.Workspace.Committed().ID
	if firstFix == next {
		t.Fatal("second save was ignored")
	}
	if next == st.Generation {
		t.Fatal("no update")
	}
	if mode == "input" {
		ui.key(input.KeyF5, 0)
	} else if err := ctx.Commands.Run("code.continue"); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		pc.Tick(1.0 / 60)
		if d.Waiting() {
			break
		}
	}
	after := d.Stopped()
	if after == nil || after.ID == st.ID || after.Generation != next || after.Stack[0].Line != line+2 || after.Stack[0].SourceHash != sha256.Sum256(c.Bytes()) {
		t.Fatalf("breakpoint after resume, have %d want %d, points %+v stopped %t", d.Generation, next, d.Points, after != nil)
	}
	if _, err := d.Source(st.ID, 0); err == nil {
		t.Fatal("old source still addressable")
	}
	n := 0
	for _, m := range s.App.ConsoleMessages() {
		if strings.HasPrefix(m.Text, "Hot reload ") {
			n++
		}
	}
	if n != 1 {
		t.Fatal("intermediate revision applied", n, s.App.ConsoleMessages())
	}
	pc.Stop()
}

package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/editor/panels/scripteditor"
)

func TestCodeRunsUnsavedTests(t *testing.T) {
	p := platformerAuthoringProject(t)
	s, err := Open(p, headless(), platformerAuthoringModule{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	ctx := s.App.Context()
	if desc, ok := ctx.Commands.Get(scripteditor.CommandAutosave); ok && desc.Checked() {
		if err := ctx.Commands.Run(scripteditor.CommandAutosave); err != nil {
			t.Fatal(err)
		}
	}
	const file = "scripts/shared/shared_test.aes"
	ctx.OpenScript(file, 1)
	s.Step()
	doc := ctx.Docs.Script(file)
	if doc == nil || !ctx.Commands.Enabled(scripteditor.CommandTestFile) {
		t.Fatal("test action unavailable")
	}
	orig := bytes.Clone(doc.Code.Bytes())
	before := s.Workspace.Committed().ID
	edit := func(from, to string) {
		off := bytes.Index(doc.Code.Bytes(), []byte(from))
		if off < 0 {
			t.Fatal(from)
		}
		doc.Code.Replace(off, len(from), to)
	}
	edit("testing.True", "testing.False")
	run := func(during func()) {
		if err := ctx.Commands.Run(scripteditor.CommandTestFile); err != nil {
			t.Fatal(err)
		}
		if ctx.Commands.Enabled(scripteditor.CommandTestFile) {
			t.Fatal("concurrent run")
		}
		if during != nil {
			during()
		}
		deadline := time.Now().Add(20 * time.Second)
		for !ctx.Commands.Enabled(scripteditor.CommandTestFile) {
			if time.Now().After(deadline) {
				t.Fatal("test task did not finish")
			}
			s.Step()
			time.Sleep(time.Millisecond)
		}
	}
	run(nil)
	found := false
	for _, msg := range s.App.ConsoleMessages() {
		if strings.Contains(msg.Text, "TestIsFloor") && strings.Contains(msg.Text, "FAIL") && msg.Path == file && msg.Line == 6 {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing link to assertion: %+v", s.App.ConsoleMessages())
	}
	problem := func(snippet string) bool {
		issues, _ := ctx.ScriptProblems(nil)
		for _, d := range issues {
			if d.Category == "tests" && d.Error && !d.Block && d.Path == file && d.Line == 6 && strings.Contains(d.Message, snippet) && d.Code != "" {
				return true
			}
		}
		return false
	}
	if !problem("TestIsFloor") {
		t.Fatal("test assertion missing from Problems")
	}
	run(func() { edit("testing.False", "testing.True") })
	if problem("TestIsFloor") {
		t.Fatal("stale test assertion in Problems")
	}
	for _, msg := range s.App.ConsoleMessages() {
		if strings.Contains(msg.Text, "TestIsFloor") && msg.Count > 1 {
			t.Fatal("published stale assertion", msg)
		}
	}
	run(nil)
	passed := false
	for _, msg := range s.App.ConsoleMessages() {
		if strings.Contains(msg.Text, "TestIsFloor") && strings.Contains(msg.Text, "PASS") && msg.Path == file {
			passed = true
		}
	}
	if !passed {
		t.Fatal("successful case missing")
	}
	edit("testing.True", "testing.NoSuchCheck")
	run(nil)
	if !problem("NoSuchCheck") {
		issues, _ := ctx.ScriptProblems(nil)
		t.Fatalf("missing compile diagnostic: %+v", issues)
	}
	edit("testing.NoSuchCheck", "testing.True")
	s.Step()
	if problem("NoSuchCheck") {
		t.Fatal("stale error after editing")
	}
	disk, err := os.ReadFile(filepath.Join(p.Root, file))
	if err != nil || !bytes.Equal(disk, orig) || s.Workspace.Committed().ID != before {
		t.Fatal("running tests changed disk or generation", err)
	}
}

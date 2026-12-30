package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/errs"
)

func TestUnknownBlocksSurvive(t *testing.T) {
	dir := t.TempDir()
	src := "project version=1 {\n  name=\"g\"\n  module=\"g\"\n  custom {\n    a=1\n    nested {\n      b=[1, 2]\n    }\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	first := p.Encode()
	if !strings.Contains(string(first), "  custom {\n    a=1\n    nested {\n      b=[1, 2]\n    }\n  }\n") {
		t.Fatalf("custom block changed:\n%s", first)
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if string(again.Encode()) != string(first) {
		t.Fatal("second round trip differs")
	}
}

func TestReplaceBlockKeepsPosition(t *testing.T) {
	p := &Project{}
	p.SetBlock(nodeOf("a"))
	p.SetBlock(nodeOf("old"))
	p.SetBlock(nodeOf("c"))
	p.ReplaceBlock(nodeOf("new"), "new", "old")
	got := ""
	for _, b := range p.Extra {
		got += b.Head + " "
	}
	if got != "a new c " {
		t.Fatalf("got %q", got)
	}
}

func TestSettingsFormats(t *testing.T) {
	const custom = "  custom {\n    value=7\n  }\n"
	for _, tc := range []struct {
		name, version string
		valid         bool
	}{
		{"legacy", "", true}, {"current", " version=1", true},
		{"unknown", " version=99", false}, {"damaged", ` version="invalid"`, false},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, FileName)
		src := "project" + tc.version + " {\n  name=\"game\"\n  module=\"game\"\n" + custom + "}\n"
		if err := os.WriteFile(path, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := Load(dir)
		if tc.valid {
			if err != nil || p.Version != 1 || p.Module != "game" {
				t.Fatalf("%s: %v", tc.name, err)
			}
			data, err := p.EncodeChecked()
			if err != nil || !strings.Contains(string(data), custom) {
				t.Fatal("lost custom settings", err)
			}
		} else if p != nil || !errs.Has(err, errs.ProjectBadFile) {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != src {
			t.Fatal("project file changed", err)
		}
		t.Logf("format settings/%s checked", tc.name)
	}
}

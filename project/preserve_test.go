package project

import (
	"bytes"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func TestProjectEditPreservesText(t *testing.T) {
	root := t.TempDir()
	file := root + "/" + FileName
	raw := strings.ReplaceAll(`// Пример
project version=1 future=2 {
 name = "Сигнал" // имя
 custom = ["//", {slot=42}]
 window { width  =  800  future={x=1} /*HERE*/ }
 addon "展示" rev=3 { url="https://example.org/a" }
 input { axis { value = -1 } }
} // конец
`, "\n", "\r\n")
	raw = strings.Replace(raw, "/*HERE*/", "// важное\r\n ", 1)
	if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(file)
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	same, _ := os.Stat(file)
	if !os.SameFile(info, same) || string(p.Encode()) != raw {
		t.Fatal("open or save reformatted the source")
	}
	orig := p.Clone()
	next := p.Clone()
	next.Window.Width = 912
	if err := p.Commit(next, p.Revision()); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil || string(data) != want {
			t.Fatalf("file %q %v, want %q", data, err, want)
		}
		if info, err := os.Stat(file); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
			t.Fatal(info, err)
		}
	}
	check(strings.Replace(raw, "800", "912", 1))
	if err := p.Commit(orig, p.Revision()); err != nil {
		t.Fatal(err)
	}
	check(raw)
	changed := p.Block("input").Clone()
	changed.SetField("enabled", aetext.Bool(true))
	p.SetBlock(changed)
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	check(strings.Replace(raw, "input { axis { value = -1 } }", "input {\r\n    enabled=true\r\n    axis {\r\n      value=-1\r\n    }\r\n  }", 1))
	p.RemoveBlock("input")
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	check(strings.Replace(raw, "input { axis { value = -1 } }", "", 1))
	if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(p.Save(), ErrChanged) {
		t.Fatal("external edit overwritten")
	}
	check(raw)
}

func TestProjectRejectsAmbiguousEdits(t *testing.T) {
	dir := t.TempDir()
	src := []byte(`project version=1 { name="one" name="two" }`)
	if err := os.WriteFile(dir+"/"+FileName, src, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "three"
	if err := p.Save(); err == nil {
		t.Fatal("changed a duplicate key")
	}
	if raw, err := os.ReadFile(p.FilePath()); err != nil || !bytes.Equal(src, raw) {
		t.Fatal("project changed")
	}
	for _, version := range []string{"-1", "0", "1.5", "false", "4294967297"} {
		if _, err := Decode(dir, []byte("project version="+version+" {}")); err == nil {
			t.Fatal(version)
		}
	}
}

func TestRenamedBlockKeepsSourceOrder(t *testing.T) {
	raw := "project version=1 { before {} old { active=true } // old block\n unknown { keep = 1 } }"
	p, err := Decode(t.TempDir(), []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	n := p.Block("old").Clone()
	n.Head = "new"
	p.ReplaceBlock(n, "old", "new")
	data, err := p.EncodeChecked()
	if err != nil || !bytes.Contains(data, []byte("} // old block\n unknown { keep = 1 } }")) || !bytes.Contains(data, []byte("before {} new {")) {
		t.Fatalf("rename %q %v", data, err)
	}
}

package edit

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/vm"
)

func TestCodeCaller(t *testing.T) {
	before := i18n.Default().Language()
	t.Cleanup(func() { i18n.Default().SetLanguage(before) })
	for _, lang := range []string{i18n.English, i18n.Russian} {
		for _, mode := range []string{"input", "driver"} {
			t.Run(lang+"/"+mode, func(t *testing.T) { testCodeCaller(t, lang, mode) })
		}
	}
}

func testCodeCaller(t *testing.T, lang, mode string) {
	t.Setenv("AEGO_LANG", lang)
	p := platformerAuthoringProject(t)
	const file = "scripts/player/player.aes"
	path := filepath.Join(p.Root, file)
	base, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := bytes.Replace(base, []byte("script PlayerController {"), []byte(`type Link struct {
    Value int
    Next []Link
}
script PlayerController {
    func Count(total int) int {
        return total + 1
    }`), 1)
	src = bytes.Replace(src, []byte("motionPhase += dt"), []byte(`var missing NodeRef
        var loop []Link
        loop = append(loop, Link{Value:7})
        loop[0].Next = loop
        var items []int
        for i := 0; i < 2051; i++ {
            items = append(items,i)
        }
        next := Count(len(items))
        motionPhase += dt`), 1)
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
	pos := func(marker string) int {
		off := bytes.Index(src, []byte(marker))
		if off < 0 {
			t.Fatal(marker)
		}
		return bytes.Count(src[:off], []byte("\n")) + 1
	}
	point := debugger.Position{File: file, Line: pos("return total + 1")}
	d.Toggle(point)
	if err := pc.Start(doc); err != nil {
		t.Fatal(err, s.App.ConsoleMessages())
	}
	for i := 0; i < 12 && !d.Waiting(); i++ {
		pc.Tick(1.0 / 60)
	}
	st := d.Stopped()
	if st == nil || len(st.Stack) < 2 || st.Stack[0].Line != point.Line || st.Stack[1].Line != pos("next := Count") {
		t.Fatal("stack", st, s.App.ConsoleMessages())
	}
	s.Step()
	s.Step()
	if got, err := s.Scripts.FrameWatch("total"); err != nil || got != "2051" {
		t.Fatal(got, err)
	}
	if err := ctx.Commands.Run("code.call_stack"); err != nil {
		t.Fatal(err)
	}
	s.Step()
	s.Step()
	if !ctx.UI.AnyPopup() {
		t.Fatal("missing stack")
	}
	in := codeTestInput(s)
	if mode == "input" {
		in.key(input.KeyDown, 0)
	} else {
		in.text("Update")
	}
	in.key(input.KeyEnter, 0)
	s.Step()
	f, c := st.Stack[1], ctx.Docs.Script(file).Code
	if d.Selected != 1 || c.Cursor() != c.Offset(f.Line-1, f.Point.Column-1) {
		t.Fatal("wrong caller", d.Selected, c.Cursor(), f)
	}
	if _, err := s.Scripts.FrameWatch("total"); err == nil {
		t.Fatal("leaked child local")
	}
	if got, err := s.Scripts.FrameWatch("missing"); err != nil || got != "nil" {
		t.Fatal(got, err)
	}
	if _, ok := d.Reference(st.ID, 1, "missing"); ok {
		t.Fatal("nil navigation")
	}
	pathToLoop := "loop" + strings.Repeat("[0].Next", vm.MaxInspectDepth/2)
	if _, err := d.Children(st.ID, 1, pathToLoop, 0, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Children(st.ID, 1, pathToLoop+"[0]", 0, 1); err == nil {
		t.Fatal("inspection depth exceeded")
	}
	if got, err := s.Scripts.FrameWatch("loop[0].Next[0].Next[0].Value"); err != nil || got != "7" {
		t.Fatal(got, err)
	}
	for i := 0; i < 2051; i += vm.MaxInspectItems {
		page, err := d.Children(st.ID, 1, "items", i, vm.MaxInspectItems)
		if err != nil || len(page) != min(2051-i, vm.MaxInspectItems) {
			t.Fatal(i, len(page), err)
		}
		for j, v := range page {
			if v.Text != strconv.Itoa(i+j) {
				t.Fatal(i, j, v)
			}
		}
	}
	if _, err := d.Children(st.ID, 1, "items", 0, vm.MaxInspectItems+1); err == nil {
		t.Fatal("unbounded page")
	}
	if err := ctx.Commands.Run("code.locals"); err != nil {
		t.Fatal(err)
	}
	s.Step()
	if !ctx.UI.AnyPopup() {
		t.Fatal("missing locals")
	}
	in.key(input.KeyEscape, 0)
	d.Toggle(point)
	in.key(input.KeyF5, 0)
	pc.Tick(1.0 / 60)
	if _, err := d.Children(st.ID, 1, "items", 0, 1); err == nil || d.Waiting() {
		t.Fatal("stale page accepted")
	}
	pc.Stop()
}

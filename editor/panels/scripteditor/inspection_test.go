package scripteditor

import (
	"strings"
	"testing"
	"testing/fstest"

	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
)

func TestInspectAtCursor(t *testing.T) {
	const path = "scripts/game/main.aes"
	const src = `package game
func A() int {
    n := 21
    return B(n+2)
}
func B(n int) int {
    k := n+5
    return k
}
`
	ws, err := workspace.Open(workspace.Config{FS: fstest.MapFS{path: &fstest.MapFile{Data: []byte(src)}}, Debug: true})
	if err != nil {
		t.Fatal(err)
	}
	build, ds := ws.Build()
	if build == nil || len(build.Modules) != 1 {
		t.Fatal(ds)
	}
	machine := vm.New(vm.Options{Budget: 1000})
	var mod *vm.Module
	for _, b := range build.Modules {
		mod, err = machine.Load(b, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	s := new(debugger.Session)
	defer s.Cancel()
	s.Bind(1, []*bytecode.Module{mod.Source()})
	s.Toggle(debugger.Position{File: path, Line: 8})
	s.Drive(machine, func() { machine.Call(mod.Func("A"), nil, nil) })
	if !s.Waiting() {
		t.Fatal("no stop", s.Points)
	}
	host := NewHost(langsvc.New(ws, nil))
	host.debug.session = s
	c := code.New([]byte(src))
	p := &Panel{host: host, doc: &document.ScriptDocument{Path: path, Code: c}, snap: host.lang.Refresh(), snapRev: c.Rev()}
	local, caller, param := strings.Index(src, "return k")+7, strings.Index(src, "n+2"), strings.Index(src, "n+5")
	check := func(off int, want string) {
		t.Helper()
		h := p.describeAt(off)
		if (want == "" && h.live != "") || (want != "" && (!h.ok || !strings.HasSuffix(h.live, want))) {
			t.Fatalf("cursor %d, want %q, got %q for %+v, frame %d", off, want, h.live, h.info, s.Selected)
		}
	}
	watch := func(off int, want string) {
		t.Helper()
		c.SetCursor(off, false)
		if got, ok := p.selectedExpression(); got != want || ok != (want != "") {
			t.Fatalf("watch at %d: %q, %v; want %q", off, got, ok, want)
		}
	}
	watch(local, "k")
	watch(caller, "")
	watch(param, "n")
	c.SetCursor(param+3, true)
	if got, ok := p.selectedExpression(); !ok || got != "n+5" {
		t.Fatal("selection", got, ok)
	}
	p.own, p.ownSet, p.ownRev = code.Selection{Anchor: local, Head: local}, true, c.Rev()
	watch(param, "k")
	p.ownSet = false
	check(local, "k = 28")
	check(param, "n = 23")
	check(caller, "")
	c.SetCursor(param, false)
	ui := new(core.Context)
	p.quickDoc(ui)
	if !strings.Contains(p.note, "n = 23") {
		t.Fatal(p.note)
	}
	s.Selected = 1
	p.drawPopups(ui)
	if p.note != "" {
		t.Fatal("stale quick documentation", p.note)
	}
	watch(param, "")
	watch(caller, "n")
	check(param, "")
	check(caller, "n = 21")
	c.SetCursor(c.Len(), false)
	c.ReplaceSelection(" ")
	watch(caller, "")
	check(caller, "")
	c.Undo()
	p.snapRev = c.Rev()
	check(caller, "n = 21")
	watch(caller, "n")
	if err := s.Resume(s.Stopped().ID, debugger.Continue, 1, debugger.Position{}); err != nil {
		t.Fatal(err)
	}
	watch(caller, "")
	check(caller, "")
}

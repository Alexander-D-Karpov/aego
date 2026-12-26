package modulecheck

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	inputmod "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/tests/modulecheck/fakephys"
)

func TestFakeProvidesInputActions(t *testing.T) {
	types, err := assembly.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	cat := assembly.Catalog{
		{ID: base.CoreID, New: func(assembly.Options) module.Module { return base.Core{} }},
		{ID: inputmod.ID, New: func(assembly.Options) module.Module { return inputmod.New() }},
		{ID: fakephys.ID, New: func(assembly.Options) module.Module { return &fakephys.Module{} }},
	}
	man, err := cat.Load(types, bind.New(), assembly.Options{})
	if err != nil {
		t.Fatal(err)
	}
	secs, err := man.LoadSections(func(string) *aetext.Node { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := man.Init(&module.InitContext{Sections: secs}); err != nil {
		t.Fatal(err)
	}
	w := engine.NewWorld("fake")
	detach, err := man.Attach(&module.AttachContext{World: w, Play: true})
	if err != nil {
		t.Fatal(err)
	}
	defer detach()
	s := inputmod.Of(w)
	if s == nil || !s.Has(fakephys.ActionKick) || !s.Has("horizontal") {
		t.Fatal("the provided action is not in the play world")
	}
	if !slices.Contains(s.Contexts(), fakephys.ContextFake) {
		t.Fatalf("stack %v", s.Contexts())
	}
}

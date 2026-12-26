package shell

import (
	"testing"

	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/panels/navigation"
	"go.akarpov.ru/aego/editor/panels/remoteart"
	"go.akarpov.ru/aego/engine/i18n"
)

func TestFeatureWindows(t *testing.T) {
	w := workspace.New(t.TempDir(), nil)
	reg := command.New()
	a := &App{ws: w, ctx: &context.Editor{Commands: reg}}
	for _, d := range a.panelCatalog() {
		switch d.Panel.(type) {
		case *navigation.Panel, *remoteart.Panel:
			if err := w.Register(d); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, id := range []string{workspace.Scene, workspace.Problems, "art.layers", "art.palette"} {
		if err := w.Register(workspace.Desc{Panel: defaultLayoutPanel(id)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range BuiltinWorkspaces() {
		if err := w.RegisterPreset(p); err != nil {
			t.Fatal(err)
		}
	}
	w.LoadLayout()
	if err := a.registerWindowCommands(); err != nil {
		t.Fatal(err)
	}
	groups := map[string]string{}
	for _, group := range a.groups("Window") {
		for _, desc := range group.items {
			groups[desc.ID] = group.title
		}
	}
	for _, tc := range []struct{ id, other, icon, group, preset string }{
		{navigation.ID, remoteart.ID, navigation.Icon, i18n.Tr("editor.menu.author_group", "Scene and assets"), workspace.Design},
		{remoteart.ID, navigation.ID, remoteart.Icon, i18n.Tr("editor.menu.art_group", "Art"), workspace.Art},
	} {
		t.Run(tc.id, func(t *testing.T) {
			if !w.Switch(tc.preset) || !w.Visible(tc.id) || w.Visible(tc.other) {
				t.Fatalf("wrong factory placement in %s", tc.preset)
			}
			id := command.WindowPrefix + tc.id
			desc, ok := reg.Get(id)
			if !ok || desc.Icon != tc.icon || groups[id] != tc.group || desc.Checked == nil || !desc.Checked() {
				t.Fatalf("bad Window entry: icon=%q group=%q", desc.Icon, groups[id])
			}
			if err := reg.Run(id); err != nil || w.Visible(tc.id) || desc.Checked() {
				t.Fatalf("window command did not close the panel: %v", err)
			}
			if err := reg.RunFromSearch(id); err != nil || !w.Visible(tc.id) || w.Focused() != tc.id {
				t.Fatalf("command palette did not reopen and focus the panel: %v", err)
			}
		})
	}
}

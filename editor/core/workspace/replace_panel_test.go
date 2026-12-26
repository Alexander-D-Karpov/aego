package workspace

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
)

type replacementPanel struct {
	id, title string
}

func (p *replacementPanel) ID() string                       { return p.id }
func (p *replacementPanel) Title() string                    { return p.title }
func (p *replacementPanel) Draw(*services.Frame, mathx.Rect) {}

func TestReplacePanelPreservesDockAndRejectsDifferentIdentity(t *testing.T) {
	w := New(t.TempDir(), nil)
	original := &replacementPanel{id: Scene, title: "old"}
	other := &replacementPanel{id: Game, title: "other"}
	register(t, w, []Desc{{Panel: original, Slot: SlotCenter}, {Panel: other, Slot: SlotCenter}})
	w.ResetLayout()
	w.Focus(Scene)
	group := w.Tree.FindPanel(Scene)
	if group == 0 || w.Tree.FindPanel(Game) != group || !w.Visible(Scene) || w.Focused() != Scene {
		t.Fatal("fixture did not establish the focused dock")
	}
	desc := w.descs[Scene]
	w.failed[Scene] = "old panel failure"
	next := &replacementPanel{id: Scene, title: "new"}
	if err := w.ReplacePanel(Scene, next); err != nil {
		t.Fatal(err)
	}
	actual, ok := w.Panel(Scene)
	if !ok || actual != next || w.Tree.FindPanel(Scene) != group || w.Tree.FindPanel(Game) != group ||
		!w.Visible(Scene) || w.Focused() != Scene || w.Tree.Title(Scene) != "new" {
		t.Fatal("replacement changed the dock, focus, visibility or panel identity")
	}
	if d := w.descs[Scene]; d.Slot != desc.Slot || d.Near != desc.Near || d.Order != desc.Order || d.Hidden != desc.Hidden || d.Icon != desc.Icon {
		t.Fatal("replacement changed its placement descriptor")
	}
	if _, ok := w.failed[Scene]; ok {
		t.Fatal("replacement inherited the old panel's failure")
	}
	for _, tc := range []struct {
		id    string
		panel Panel
	}{{Scene, nil}, {Scene, other}, {"missing", &replacementPanel{id: "missing"}}} {
		if err := w.ReplacePanel(tc.id, tc.panel); err == nil {
			t.Fatal("accepted an invalid replacement", tc.id)
		}
	}
	if actual, _ := w.Panel(Scene); actual != next || w.Tree.FindPanel(Scene) != group || w.Focused() != Scene {
		t.Fatal("rejected replacement changed the existing panel or dock")
	}
}

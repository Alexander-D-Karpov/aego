package gameui

import (
	"testing"

	"go.akarpov.ru/aego/contracts/portrait"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/uidoc"
)

type portraitProbe struct {
	owner  ids.NodeID
	active bool
}

func (p *portraitProbe) Portrait(owner ids.NodeID, seat int, position string, reduced bool) (portrait.Face, bool) {
	if seat != 0 || position != "left" || owner != p.owner || !p.active {
		return portrait.Face{}, false
	}
	id := ids.AssetID{Lo: 2}
	if reduced {
		id.Lo = 1
	}
	return portrait.Face{Sprite: id, Mirror: true}, true
}

func TestLivePortraitSlot(t *testing.T) {
	const role = `image portrait=left rect=[0,0,92,92] sprite=asset("00000000000000000000000000000009")`
	h, k, s := controls(t, controlSource(role))
	h.world = engine.NewWorld("portraits")
	probe := &portraitProbe{s.id, true}
	look := func(want uint64, mirror bool) {
		t.Helper()
		a := s.template.Items[1].Element.Appearance
		st := h.paintStyle(s, 1, 0)
		if flip := h.applyPortrait(s, a, &st); flip != mirror || st.Sprite.Lo != want || h.element(k, s, 1).Style.Sprite != st.Sprite {
			t.Fatal("sprite", st.Sprite, flip)
		}
	}
	look(9, false)
	h.world.SetView(portrait.ServiceID, probe)
	look(2, true)
	h.SetReducedMotion(true)
	look(1, true)
	probe.active = false
	look(0, false)
	h.world.RemoveService(portrait.ServiceID)
	look(9, false)
	for _, bad := range []string{"image portrait=alien", "image portrait=1", "button portrait=active"} {
		if _, err := uidoc.Parse([]byte(controlSource(bad)), "bad"); err == nil {
			t.Fatal(bad)
		}
	}
}

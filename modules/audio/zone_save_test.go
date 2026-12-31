package audio

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

type zoneRefs struct{ *scene.Scene }

func (r zoneRefs) RefValue(h scene.NodeHandle) (aetext.Value, bool) {
	return aetext.NodeRef(r.ID(h).String()), r.IsAlive(h)
}
func (r zoneRefs) ResolveRef(v aetext.Value) (scene.NodeHandle, bool) {
	id, err := ids.ParseNodeID(v.Str)
	h := r.Handle(id)
	return h, err == nil && !h.IsZero() && r.IsAlive(h)
}

func TestZoneOrderSurvivesSaveAndTeleport(t *testing.T) {
	s, mx, _, _ := stereoFixture(t)
	s.world.SetService(ServiceID, s)
	refs := zoneRefs{s.scene}
	add := func(left, gain, fade float32) scene.NodeHandle {
		h := s.scene.Create(s.scene.Root(), "Room")
		z := scene.Add[AudioZone2D](s.scene, h)
		*z = DefaultZone()
		z.Area = mathx.Rect{X: left, Y: -1, W: 4, H: 2}
		z.Gain, z.FadeTime = gain, fade
		return h
	}
	a := add(-3, .25, .02)
	b := add(-1, .75, .04)
	s.scene.Flush()
	s.scene.UpdateTransforms()
	at := func(x, g, fade float32) {
		t.Helper()
		s.listen = mathx.V2(x, 0)
		s.updateZones()
		if s.WorldBusGain(BusMusic) != g || s.fades[BusMusic] != fade {
			t.Fatalf("at %v gain=%v fade=%v want %v %v", x, s.WorldBusGain(BusMusic), s.fades[BusMusic], g, fade)
		}
		mx.Skip(4800)
		if mx.BusGain(int(BusMusic)) != g {
			t.Fatal("mixer", mx.BusGain(int(BusMusic)), g)
		}
	}
	at(2, .75, .04)
	at(0, .25, .02)
	sec := zoneSection{}
	node := &aetext.Node{}
	if err := sec.Save(s.world, save.NewWriter(node, refs)); err != nil {
		t.Fatal(err)
	}
	slot, err := save.Decode(save.Encode(&save.Doc{Sections: []save.Section{{ID: "audio.zones", Version: 1, Node: node}}}), "slot")
	if err != nil {
		t.Fatal(err)
	}
	saved := slot.Sections[0].Node
	if len(saved.Blocks) != 2 {
		t.Fatal(saved)
	}
	at(20, 1, .02)
	at(-2, .25, .02)
	at(0, .75, .04)
	bad := saved.Clone()
	bad.Blocks[1] = bad.Blocks[0]
	if err := sec.Load(s.world, save.NewReader(bad, refs)); err == nil {
		t.Fatal("duplicate accepted")
	}
	at(0, .75, .04)
	if err := sec.Load(s.world, save.NewReader(saved, refs)); err != nil {
		t.Fatal(err)
	}
	at(0, .25, .02)
	z, _ := scene.Get[AudioZone2D](s.scene, b)
	z.Priority = 2
	at(0, .75, .04)
	z.Priority = 0
	at(0, .25, .02)
	s.scene.Destroy(a)
	s.scene.Flush()
	at(0, .75, .04)
	if err := sec.Load(s.world, save.NewReader(saved, refs)); err != nil {
		t.Fatal(err)
	}
	at(0, .75, .04)
	sec.LoadAbsent(s.world)
	at(-20, 1, .04)
}

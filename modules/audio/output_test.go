//go:build !aego_runtime

package audio

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/scene"
)

func TestOutputKeepsLegacyBusAndRejectsDeletedRoute(t *testing.T) {
	s, _, _, clip := stereoFixture(t)
	cfg := MixSettings{Children: []ChildBus{{ID: "radio", Parent: "voice"}, {ID: "cave", Parent: "ambience"}}, Sends: []SendRoute{{From: "music", To: "cave", Room: "hall"}}}
	names := mixerSection().Names
	if !slices.Equal(names(&cfg, "outputs"), []string{"cave", "radio"}) || !slices.Equal(names(&cfg, "returns"), []string{"cave"}) {
		t.Fatal("output lists")
	}
	routes, err := cfg.Buses()
	if err != nil {
		t.Fatal(err)
	}
	mx, err := mix.New(mix.Config{SampleRate: 48000, Channels: 2, Buses: routes})
	if err != nil {
		t.Fatal(err)
	}
	s.m.routes, s.m.mixer = routes, mx
	event := DefaultEvent()
	event.Bus, event.Loop, event.Variants = BusUI, true, []ClipRef{{ID: clip}}
	event.MaxVoices = 1
	key := ids.NewAssetID()
	owner := scene.NodeHandle{}
	if s.Trigger(key, &event, owner) == 0 {
		t.Fatal("legacy event")
	}
	channels(mx)
	if mx.Stats(int(BusUI)).Voices != 1 {
		t.Fatal("lost legacy route")
	}
	event.Output, event.Cooldown = "deleted", 10
	before := s.rng.State()
	if s.Trigger(key, &event, owner) != 0 || s.coolIndex(key) >= 0 || s.rng.State() != before || s.recs[0].stopped {
		t.Fatal("missing route stole voice, advanced RNG or used cooldown")
	}
	event.Output = "radio"
	if s.Trigger(key, &event, owner) == 0 {
		t.Fatal("project route")
	}
	channels(mx)
	route, _ := mx.Bus("radio")
	if stat := mx.Stats(route); stat.Voices != 1 || stat.RMS[0] <= 0 || mx.Stats(int(BusVoice)).RMS[0] <= 0 {
		t.Fatal("no samples on route", stat)
	}
}

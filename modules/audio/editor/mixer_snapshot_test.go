package editor

import (
	"testing"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

func TestMixerBusReferenceList(t *testing.T) {
	s := &audio.MixSettings{Voice: "dialogue", Children: []audio.ChildBus{{ID: "dialogue", Parent: "voice"}, {ID: "pilot", Parent: "dialogue"}},
		Sends: []audio.SendRoute{{From: "dialogue", To: "ambience", Gain: .2, Room: "small"}}, Ducks: []audio.DuckRule{{Target: "music", Ducking: mix.Ducking{Source: "dialogue", Gain: .25}}}}
	ed := &context.Editor{}
	if _, err := s.Buses(); err != nil {
		t.Fatal(err)
	}
	if got := references(ed, s, "dialogue"); len(got) != 4 {
		t.Fatal(got)
	}
	if got := references(ed, s, "pilot"); len(got) != 0 {
		t.Fatal(got)
	}
	if audio.CanAddBus(s, "dialogue") || audio.CanAddBus(s, "music") || audio.CanAddBus(s, "bad bus") || !audio.CanAddBus(s, "station") {
		t.Fatal("id validation")
	}
}

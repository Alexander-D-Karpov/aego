package audio

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

func TestSignalProjectMixer(t *testing.T) {
	raw, err := os.ReadFile("../../examples/last-signal/project.aego")
	if err != nil {
		t.Fatal(err)
	}
	project, err := aetext.Parse(raw, "project.aego")
	if err != nil {
		t.Fatal(err)
	}
	section := project.Block(RoutingID, "")
	if section == nil {
		t.Fatal("missing audio routing")
	}
	var a, b MixSettings
	if err := decodeMixer(section, &a); err != nil {
		t.Fatal(err)
	}
	n := &aetext.Node{Head: RoutingID}
	encodeMixer(&a, n)
	rn, err := aetext.Parse(aetext.Write(n), "roundtrip")
	if err != nil {
		t.Fatal(err)
	}
	if err := decodeMixer(rn, &b); err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal(err, a, b)
	}
	want, err := a.Buses()
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 8 || want[7].ID != "radio" || want[6].ID != "echo" || want[7].Parent != "voice" || want[7].Sends[0].Room.Wet <= 0 || want[1].Duck.Source != "voice" || a.Voice != "radio" {
		t.Fatal(want)
	}
	b.Children[0], b.Children[1] = b.Children[1], b.Children[0]
	got, err := b.Buses()
	if err != nil || !reflect.DeepEqual(want, got) {
		t.Fatal(err, got)
	}
	b.Ducks[0].Gain = 0
	if got[1].Duck.Gain == 0 {
		t.Fatal("live settings leaked into compiled routes")
	}
	m := New()
	m.mixer, err = mix.New(mix.Config{Buses: got, Block: 128, SampleRate: 48000, Channels: 2, Voices: 2})
	if err != nil {
		t.Fatal(err)
	}
	m.SetBusVolume(7, .75)
	m.SetBusMuted(7, true)
	m.SetBusSolo(7, true)
	if !m.BusMuted(7) || !m.BusSolo(7) || m.BusVolume(7) != .75 {
		t.Fatal("child bus inaccessible")
	}
	m.ResetSession()
	if m.BusMuted(7) || m.BusSolo(7) || m.BusVolume(7) != 1 {
		t.Fatal("stale session")
	}
}

func TestMixerSectionRejectsAmbiguousGraph(t *testing.T) {
	for _, body := range []string{
		"bus {id=master parent=music}", "bus {id=radio parent=lost}",
		"bus {id=radio parent=radio}", "bus {id=h parent=music extra=true}",
		"send {from=voice to=echo gain=1}", "send {from=sfx to=ui gain=1} send {from=ui to=sfx gain=1}",
		"send {from=sfx to=ui gain=0.3 pre=1}", "send {from=sfx to=ui gain=0.3 gain=0.1}",
		"send {from=sfx to=ui gain=0.3 room=unknown}", "send {from=sfx to=ui}",
		"voice=music", "voice=unknown", "bus {id=x parent=sfx} voice=x",
		"send {from=music to=voice gain=1} duck {target=music source=voice gain=0.4 attack=0 hold=0 release=1}",
	} {
		n, err := aetext.Parse([]byte(RoutingID+" { "+body+" }"), "bad.aego")
		if err != nil {
			t.Fatal(body, err)
		}
		var s MixSettings
		if decodeMixer(n, &s) != nil {
			continue
		}
		if err := mixerSection().Validate(&s); err == nil || !strings.Contains(err.Error(), CodeRouting) {
			t.Fatalf("missing routing diagnostic: %s, %v", body, err)
		}
		if _, err := s.Buses(); err == nil {
			t.Error("accepted", body)
		}
	}
	var legacy *MixSettings
	got, err := legacy.Buses()
	if err != nil || !reflect.DeepEqual(got, BusDescs()) {
		t.Fatal(err, got)
	}
}

func TestProjectVoiceReturnAndControlBackpressure(t *testing.T) {
	s := MixSettings{Children: []ChildBus{{ID: "radio", Parent: "voice"}, {ID: "echo", Parent: "ambience"}}, Sends: []SendRoute{{From: "radio", To: "echo", Room: "small", Gain: .5}}, Ducks: []DuckRule{{Target: "music", Ducking: mix.Ducking{Source: "voice", Gain: .2, Attack: .01, Hold: .02, Release: .03}}}}
	m := New()
	var err error
	m.routes, err = s.Buses()
	if err != nil {
		t.Fatal(err)
	}
	m.mixer, err = mix.New(mix.Config{SampleRate: 48000, Channels: 2, Buses: m.routes})
	if err != nil {
		t.Fatal(err)
	}
	mx := m.Mixer()
	tone := &mix.Memory{PCM: make([]float32, 512), Rate: 48000, Channels: 1}
	for i := range tone.PCM {
		tone.PCM[i] = .1
	}
	if !m.Play(tone, "radio", PlayOptions{Loop: true}).Valid() {
		t.Fatal("missing voice route")
	}
	out := make([]float32, 9600)
	mx.Mix(out)
	if mx.Stats(6).Peak[0] == 0 || mx.Stats(5).Peak[1] == 0 {
		t.Fatalf("missing wet or dry signal %+v %+v", mx.Stats(6), mx.Stats(5))
	}
	if g, _ := mx.DuckLevel(1); g != .2 {
		t.Fatal(g)
	}
	for mx.SetBusGain(1, 1) {
	}
	m.setDucking(false)
	m.SetBusVolume(7, .5)
	m.SetBusVolume(7, .75)
	m.SetBusSolo(7, true)
	m.SetBusSolo(7, false)
	if m.dirtySession == 0 || m.dirtySolo == 0 || m.dirtyDuck == 0 {
		t.Fatal("lost retry")
	}
	mx.Mix(out)
	m.retryControls()
	mx.Mix(out)
	if m.dirtySession|m.dirtySolo|m.dirtyDuck != 0 || mx.BusGain(7) != .75 || mx.Stats(6).Peak[0] == 0 {
		t.Fatal("lost latest target")
	}
	if g, h := mx.DuckLevel(1); g != 1 || h != 0 {
		t.Fatal(g, h)
	}
	m.SetBusMuted(BusVoice, true)
	mx.Mix(out)
	mx.Mix(out)
	if mx.Stats(6).Peak[0] != 0 || mx.Stats(5).Peak[1] != 0 {
		t.Fatal("voice mute leaked through room")
	}
}

func TestCustomRoomRoundTrip(t *testing.T) {
	const route = "audio.mixer {send {from=music to=ambience gain=0.5 room=custom "
	const params = "preDelay=0.25 decay=0.1 damping=0.25 size=1 width=0.5 wet=0"
	load := func(text string) (MixSettings, error) {
		var settings MixSettings
		n, err := aetext.Parse([]byte(text), "room.aego")
		if err == nil {
			err = decodeMixer(n, &settings)
		}
		if err == nil {
			_, err = settings.Buses()
		}
		return settings, err
	}
	src, err := load(route + params + "}}")
	if err != nil {
		t.Fatal(err)
	}
	n := &aetext.Node{Head: RoutingID}
	encodeMixer(&src, n)
	dst, err := load(string(aetext.Write(n)))
	if err != nil || !reflect.DeepEqual(src, dst) {
		t.Fatal(err, src, dst)
	}
	out, err := dst.Buses()
	if err != nil {
		t.Fatal(err)
	}
	room := out[BusMusic].Sends[0].Room
	if room.Decay != .1 || room.PreDelay != .25 || room.Damping != .25 || room.Size != 1 || room.Width != .5 || room.Wet != 0 {
		t.Fatal(room)
	}
	for _, text := range []string{
		route + "}}", route + "preDelay=0 decay=0.1 damping=0 size=0 width=0}}",
		route + "preDelay=0 decay=9 damping=0 size=0 width=0 wet=1}}",
		route + "preDelay=0 decay=0 damping=0 size=0 width=0 wet=0}}",
		"audio.mixer {send {from=music to=ambience gain=0.2 room=hall wet=0}}",
	} {
		if _, err := load(text); err == nil {
			t.Fatal("accepted incomplete, out-of-range or ambiguous room", text)
		}
	}
}

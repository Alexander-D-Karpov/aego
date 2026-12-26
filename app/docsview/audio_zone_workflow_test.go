//go:build aego_editor

package docsview

import (
	"encoding/json"
	"math"
	"testing"

	"go.akarpov.ru/aego/app/playground"
	"go.akarpov.ru/aego/modules/audio"
)

func TestAudioZoneControlsChangeMusicInRunningWorld(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := p.Docs().Get(audio.NameZone)
	code, err := p.TryCode(entry.TryScript)
	if err != nil {
		t.Fatal(err)
	}
	a := newHeadless(t)
	call := func(method string, args any) {
		t.Helper()
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if reply := a.Call(method, b); reply.Error != "" {
			t.Fatal(method, reply.Error)
		}
	}
	call("control", map[string]any{"enabled": true})
	call("load", map[string]any{"scene": entry.Try, "select": entry.TrySelect, "code": code, "artifacts": entry.TryArtifacts})
	advance := func(frames int, keys ...string) {
		t.Helper()
		call("advance", map[string]any{"frames": frames, "keys": keys})
		if err := a.Step(frames); err != nil {
			t.Fatal(err)
		}
	}
	target := func(want float32) {
		t.Helper()
		got := audio.Of(a.session.Controller().World()).WorldBusGain(audio.BusMusic)
		if math.Abs(float64(got-want)) > .0001 {
			t.Fatalf("music target %v, want %v", got, want)
		}
	}
	set := func(field string, value any) {
		t.Helper()
		call("set", map[string]any{"component": audio.NameZone, "field": field, "value": value})
		advance(4)
	}
	advance(4)
	target(.25)
	advance(23, "D")
	target(.85)
	set("Priority", 2)
	advance(23, "D")
	target(.25)
	set("Area", []float32{1, -1.5, 4, 3})
	target(1)
	call("reset", nil)
	advance(4)
	set("Bus", 2)
	target(1)
	call("reset", nil)
	advance(4)
	set("FadeTime", 2)
	advance(45, "A")
	target(1)
	m := audio.ModuleOf(a.e).Mixer()
	// Drive the same mixer used by the headless audio device through the end of the fade.
	m.Mix(make([]float32, 2*m.SampleRate()/10))
	early := m.BusGain(int(audio.BusMusic))
	m.Mix(make([]float32, 4*m.SampleRate()))
	if end := m.BusGain(int(audio.BusMusic)); early >= end || math.Abs(float64(end-1)) > .001 {
		t.Fatalf("expected rising music fade, got %v -> %v", early, end)
	}
	if messages := errorsOf(a); len(messages) != 0 {
		t.Fatalf("runtime errors: %v", messages)
	}
}

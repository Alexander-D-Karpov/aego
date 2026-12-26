package mix

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/modules/audio/core/dsp"
)

func TestRoomPauseFreezesTail(t *testing.T) {
	room, _ := dsp.RoomPreset("small")
	play := func(pause bool) []float32 {
		m := newMixer(t, routing(false, room)...)
		m.Play(PlayParams{Memory: dc(.4, 256), Gain: 1, Bus: 3})
		render(m, 512)
		if pause {
			if !m.PauseAll() {
				t.Fatal("pause refused")
			}
			if slices.ContainsFunc(render(m, rate/2), func(f float32) bool { return f != 0 }) {
				t.Fatal("reverb audible during device pause")
			}
			if !m.ResumeAll() {
				t.Fatal("resume refused")
			}
		}
		return render(m, rate/2)
	}
	want := play(false)
	if !slices.ContainsFunc(want, func(f float32) bool { return f != 0 }) || !slices.Equal(want, play(true)) {
		t.Fatal("lost or advanced tail")
	}
}

func TestRoomReopenAndIdle(t *testing.T) {
	r, _ := dsp.RoomPreset("tunnel")
	m := newMixer(t, routing(true, r)...)
	m.Play(PlayParams{Memory: dc(.25, 128), Gain: 1, Bus: 3})
	render(m, 512)
	m.SetSampleRate(44100)
	if m.SampleRate() != 44100 || slices.ContainsFunc(render(m, 22050), func(f float32) bool { return f != 0 }) {
		t.Fatal("old rate leaked into new output")
	}
	m.SetSampleRate(rate)
	m.SetSend(3, 2, 0, .01)
	render(m, rate/2)
	if m.buses[3].sends[0].level.value != 0 {
		t.Fatal("send stuck while silent")
	}
	m.Play(PlayParams{Memory: dc(.25, 128), Gain: 1, Bus: 3})
	render(m, 512)
	if slices.ContainsFunc(render(m, rate/2), func(f float32) bool { return f != 0 }) {
		t.Fatal("inactive send leaked after re-entry")
	}
	m.SetSend(3, 2, 1, .01)
	render(m, rate/2)
	m.Play(PlayParams{Memory: dc(.25, 128), Gain: 1, Bus: 3})
	render(m, 512)
	if !slices.ContainsFunc(render(m, rate/2), func(f float32) bool { return f != 0 }) {
		t.Fatal("no return after reopen")
	}
}

func TestWetZeroIsSilent(t *testing.T) {
	room, _ := dsp.RoomPreset("hall")
	room.Wet = 0
	m := newMixer(t, routing(false, room)...)
	m.Play(PlayParams{Memory: dc(.25, 512), Gain: 1, Bus: 3, Loop: true})
	render(m, rate/2)
	if m.Stats(2).Peak != [2]float32{} || m.Stats(3).Peak[0] <= 0 {
		t.Fatal("unexpected dry duplicate or lost source", m.Stats(2), m.Stats(3))
	}
}

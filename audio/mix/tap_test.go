package mix

import (
	"slices"
	"sync"
	"testing"
)

func TestTapMatchesMaster(t *testing.T) {
	m := newMixer(t)
	if !m.Play(PlayParams{Memory: dc(.45, 128), Gain: 1, Pitch: 1, Loop: true}).Valid() {
		t.Fatal("voice")
	}
	tap, err := m.TapOutput(8192)
	if err != nil {
		t.Fatal(err)
	}
	defer tap.Stop()
	if _, err = m.TapOutput(8); err == nil {
		t.Fatal("overlap")
	}
	live := render(m, 1024)
	got := make([]float32, len(live))
	if n := tap.Read(got); n != 0 || !slices.Equal(live, got) || got[526] == 0 {
		t.Fatal(n, live[526], got[526])
	}
	if !m.SetBusMute(m.master, true) {
		t.Fatal("mute")
	}
	muted := render(m, 1024)
	if n := tap.Read(got); n != 0 || !slices.Equal(muted, got) || got[2024] != 0 {
		t.Fatal(n, muted[2024], got[2024])
	}
	if n := testing.AllocsPerRun(100, func() { m.Mix(live); tap.Read(got) }); n != 0 {
		t.Fatal(n)
	}
	m.SetSampleRate(32000)
	m.Mix(live)
	if !tap.RateChanged() || tap.Read(got) != 1024 {
		t.Fatal("rate change must not corrupt the track")
	}
	tap.Stop()
	other, err := m.TapOutput(16)
	if err != nil {
		t.Fatal(err)
	}
	tap.Stop()
	if _, err = m.TapOutput(16); err == nil {
		t.Fatal("old tap removed the new one")
	}
	other.Stop()
}

func TestTapDropsAtOriginalTime(t *testing.T) {
	m := newMixer(t)
	tap, err := m.TapOutput(2)
	if err != nil {
		t.Fatal(err)
	}
	defer tap.Stop()
	tap.push([]float32{1, 2, 3, 4, 5, 6})
	got := make([]float32, 8)
	tap.Read(got[:2])
	tap.push([]float32{7, 8})
	if n := tap.Read(got[2:]); n != 1 || !slices.Equal(got, []float32{1, 2, 3, 4, 0, 0, 7, 8}) || tap.Dropped() != 1 {
		t.Fatal(n, got, tap.Dropped())
	}
	if n := tap.Read(got[:2]); n != 1 {
		t.Fatal(n)
	}
	tap.push([]float32{9, 10, 11, 12})
	if n := tap.Read(got[:2]); n != 0 || got[0] != 11 || got[1] != 12 {
		t.Fatal(n, got)
	}
	m.Skip(2)
	tap.push([]float32{13, 14})
	if n := tap.Read(got[:6]); n != 2 || !slices.Equal(got[:6], []float32{0, 0, 0, 0, 13, 14}) {
		t.Fatal(n, got)
	}
}

func TestTapConcurrent(t *testing.T) {
	m := newMixer(t)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 2000 {
			var p [64]float32
			m.Mix(p[:])
		}
	}()
	for range 100 {
		tap, err := m.TapOutput(100)
		if err != nil {
			t.Fatal(err)
		}
		var p [30]float32
		for range 100 {
			tap.Read(p[:])
		}
		tap.Stop()
	}
	wg.Wait()
}

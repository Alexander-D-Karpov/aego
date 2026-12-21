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
			tap.ReadyPCM(len(p) / 2)
			tap.Read(p[:])
		}
		tap.Stop()
	}
	wg.Wait()
}

func TestPacedRecordingTracksDeviceClock(t *testing.T) {
	for _, produced := range []int{1920, 2048, 2176} {
		m := newMixer(t)
		tap, err := m.TapOutput(65536)
		if err != nil {
			t.Fatal(err)
		}
		source := make([]float32, 2*produced)
		out := make([]float32, 4096)
		for i := range produced {
			source[2*i], source[2*i+1] = 0.25, -0.5
		}
		tap.push(source)
		for i := range 3000 {
			tap.push(source)
			if n := tap.ReadPaced(out, 2048); n != 0 {
				t.Fatal("missing", produced, i, n)
			}
			for j := 0; j < len(out); j += 2 {
				if out[j] != 0.25 || out[j+1] != -0.5 {
					t.Fatal("stereo", produced, i, j, out[j])
				}
			}
		}
		if tap.Dropped() != 0 || tap.audio.Len() > 4096 {
			t.Fatal(produced, tap.Dropped(), tap.audio.Len())
		}
		tap.Stop()
	}
}

func TestPacedRecordingHoldsPulseTiming(t *testing.T) {
	for _, rateScale := range []int{94, 100, 106} {
		m := newMixer(t)
		tap, err := m.TapOutput(65536)
		if err != nil {
			t.Fatal(err)
		}
		const n = 2048
		const seconds = 65
		source := make([]float32, 2*2304)
		encoded := make([]float32, 2*n)
		step := func(i int) {
			start := i * n * rateScale / 100
			end := (i + 1) * n * rateScale / 100
			pcm := source[:(end-start)*2]
			clear(pcm)
			for j := start; j < end; j++ {
				if j%(rate*rateScale/100) < 32 {
					pcm[(j-start)*2] = 0.8
				}
			}
			tap.push(pcm)
		}
		peak := [seconds]int{}
		step(0)
		for i := range rate * seconds / n {
			step(i + 1)
			if missing := tap.ReadPaced(encoded, n); missing != 0 {
				t.Fatal(rateScale, i, missing)
			}
			for j := range n {
				if encoded[2*j+1] != 0 {
					t.Fatal("leak to right channel")
				}
				if encoded[2*j] > 0.4 {
					at := i*n + j
					second := (at + rate/2) / rate
					if second < seconds {
						offset := at - second*rate
						if offset < -rate/30 || offset > rate/30 {
							t.Fatal("pulse outside one video frame", rateScale, second, offset)
						}
						peak[second]++
					}
				}
			}
		}
		for i, p := range peak {
			if p < 16 || p > 48 {
				t.Fatal("missing or duplicated pulse", rateScale, i, p)
			}
		}
		clear(source)
		if a := testing.AllocsPerRun(50, func() { tap.push(source[:n*2]); tap.ReadPaced(encoded, n) }); a != 0 {
			t.Fatal(a)
		}
		tap.Stop()
	}
}

func TestReadyPCMCountsPublishedFrames(t *testing.T) {
	m := newMixer(t)
	tap, err := m.TapOutput(8)
	if err != nil {
		t.Fatal(err)
	}
	defer tap.Stop()
	var b [16]float32
	for i := 0; i < 32; i++ {
		if tap.ReadyPCM(1) {
			t.Fatal("empty", i)
		}
		tap.push(b[:4])
		tap.push(b[:8])
		if !tap.ReadyPCM(6) || tap.ReadyPCM(7) {
			t.Fatal("queued", i)
		}
		tap.Read(b[:2])
		if !tap.ReadyPCM(5) || tap.ReadyPCM(6) {
			t.Fatal("partial", i)
		}
		tap.Read(b[:8])
		if !tap.ReadyPCM(1) || tap.ReadyPCM(2) {
			t.Fatal("pending", i)
		}
		tap.Read(b[:2])
	}
	tap.Discard(4)
	tap.push(b[:10])
	if !tap.ReadyPCM(1) || tap.ReadyPCM(2) {
		t.Fatal("discard")
	}
}

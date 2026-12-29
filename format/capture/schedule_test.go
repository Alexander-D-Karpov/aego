package capture_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/tests/clockmovie"
)

func TestTenSecondRecording(t *testing.T) {
	p, err := capture.NewPlan(clockmovie.Config())
	if err != nil || p.Frames() != 300 || p.Samples() != 480000 {
		t.Fatal(p, err)
	}
	b := matroska.NewBuffer(8 << 20)
	n := 0
	err = p.Encode(t.Context(), b, clockmovie.Counter{}, func(v capture.Progress) {
		n++
		if v.Frames != n || v.Samples != int64(n)*1600 {
			t.Fatal(v)
		}
	})
	if err != nil || n != 300 {
		t.Fatal(n, err)
	}
	if file := os.Getenv("AEGO_RECORDING_PROBE"); file != "" {
		f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.Write(b.Bytes())
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
	m, err := matroska.Open(bytes.NewReader(b.Bytes()), int64(len(b.Bytes())))
	if err != nil {
		t.Fatal(err)
	}
	if m.Format() != p.Config().Format || m.Frames() != 300 || m.Samples() != 480000 || m.Duration() != 10*matroska.Second {
		t.Fatal(m.Format(), m.Frames(), m.Samples(), m.Duration())
	}
	pcm := make([]int16, 3200)
	for n := range 300 {
		i := n * 197 % 300
		wantPTS := (int64(i)*matroska.Second + 15) / 30
		if m.PTS(i) != wantPTS || m.FrameAt(wantPTS) != i {
			t.Fatal("seek", i, m.PTS(i), wantPTS)
		}
		picture, err := m.Decode(i)
		if err != nil {
			t.Fatal(err)
		}
		for bit := range 9 {
			r, _, _, _ := picture.At(14+16*bit, 14).RGBA()
			if (r > 32000) != (i&(1<<bit) != 0) {
				t.Fatal("wrong picture", i, bit)
			}
		}
		flash := i == 30 || i == 150 || i == 270
		r, _, _, _ := picture.At(80, 44).RGBA()
		if (r > 55000) != flash {
			t.Fatal("flash", i)
		}
		if got, err := m.ReadPCM(pcm, int64(i)*1600); got != 1600 || err != nil {
			t.Fatal(i, got, err)
		}
		for j, v := range pcm {
			var want int16
			if flash && j == 0 {
				want = 18200
			}
			if flash && j == 1 {
				want = -15400
			}
			if v != want {
				t.Fatal(i, j, v, want)
			}
		}
	}
	t.Log("300 frames, 480000 stereo pairs, three timed pulses")
}

func TestFractionalCut(t *testing.T) {
	c := clockmovie.Config()
	c.In = media.Second + 7*media.Millisecond
	c.Out = c.In + 10*media.Second
	c.FPS = media.Rate{Num: 30000, Den: 1001}
	p, err := capture.NewPlan(c)
	if err != nil || p.Frames() != 300 || p.Samples() != 480000 {
		t.Fatal(p, err)
	}
	first := int64(48336)
	for i := range p.Frames() {
		row, err := p.Frame(i)
		want := first + (int64(i)*8008+2)/5
		end := min(first+480000, first+(int64(i+1)*8008+2)/5)
		if err != nil || row.At != c.In+media.Tick(i)*2354352 || row.PTS != (int64(i)*1001*matroska.Second+15000)/30000 || row.FirstSample != want || row.EndSample != end {
			t.Fatal(i, row, err, want, end)
		}
	}
	if _, err = p.Frame(p.Frames()); err == nil {
		t.Fatal("frame after Out")
	}
	c.In, c.Out = 0, media.Second*1001/30
	p, err = capture.NewPlan(c)
	if err != nil || p.Frames() != 1000 || p.Samples() != 1601600 {
		t.Fatal(p, err)
	}
}

func TestRecordingStops(t *testing.T) {
	p, _ := capture.NewPlan(clockmovie.Config())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b := matroska.NewBuffer(4 << 20)
	err := p.Encode(ctx, b, clockmovie.Counter{}, func(v capture.Progress) {
		if v.Frames == 4 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = matroska.Open(bytes.NewReader(b.Bytes()), int64(len(b.Bytes()))); err == nil {
		t.Fatal("cancelled stream appears final")
	}
	if err = p.Encode(t.Context(), matroska.NewBuffer(4096), clockmovie.Counter{}, nil); err == nil {
		t.Fatal("capacity ignored")
	}
	for _, breakIt := range []func(*capture.Config){
		func(c *capture.Config) { c.FPS.Den = 0 }, func(c *capture.Config) { c.FPS.Num = 241 }, func(c *capture.Config) { c.In = -1 }, func(c *capture.Config) { c.Out = 0 }, func(c *capture.Config) { c.Format.Width = 1 << 30 }, func(c *capture.Config) { c.Format.Rate = 0 }, func(c *capture.Config) { c.Out = 24 * 3600 * media.Second },
	} {
		c := clockmovie.Config()
		breakIt(&c)
		if _, err = capture.NewPlan(c); err == nil {
			t.Fatal("accepted", c)
		}
	}
}

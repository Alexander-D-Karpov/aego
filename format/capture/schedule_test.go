package capture

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"os"
	"testing"

	media "aego/core/mediatime"
	"aego/format/matroska"
)

type signals struct{}

func (signals) Render(_ context.Context, row Frame, img *image.RGBA, pcm []int16) error {
	put := func(x, y, w, h int, c color.RGBA) {
		draw.Draw(img, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
	}
	put(0, 0, 160, 90, color.RGBA{16, 34, 52, 255})
	put(0, 76, 160, 14, color.RGBA{21, 153, 124, 255})
	for bit := range 9 {
		if row.Index&(1<<bit) != 0 {
			put(8+bit*16, 8, 12, 12, color.RGBA{238, 184, 87, 255})
		}
	}
	put(4+row.Index%144, 58, 10, 10, color.RGBA{93, 179, 238, 255})
	for _, sec := range []int64{1, 5, 9} {
		at := sec * 48000
		if row.FirstSample <= at && at < row.EndSample {
			put(74, 38, 12, 12, color.RGBA{255, 255, 255, 255})
			pcm[2*(at-row.FirstSample)] = 18200
			pcm[2*(at-row.FirstSample)+1] = -15400
		}
	}
	return nil
}

func testConfig() Config {
	return Config{Format: matroska.Format{Width: 160, Height: 90, Channels: 2, Rate: 48000}, FPS: media.Rate{Num: 30, Den: 1}, Out: 10 * media.Second}
}

func TestTenSecondRecording(t *testing.T) {
	p, err := NewPlan(testConfig())
	if err != nil || p.Frames() != 300 || p.Samples() != 480000 {
		t.Fatal(p, err)
	}
	b := matroska.NewBuffer(8 << 20)
	n := 0
	err = p.Encode(t.Context(), b, signals{}, func(v Progress) {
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
}

func TestFractionalCut(t *testing.T) {
	c := testConfig()
	c.In = media.Second + 7*media.Millisecond
	c.Out = c.In + 10*media.Second
	c.FPS = media.Rate{Num: 30000, Den: 1001}
	p, err := NewPlan(c)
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
	p, err = NewPlan(c)
	if err != nil || p.Frames() != 1000 || p.Samples() != 1601600 {
		t.Fatal(p, err)
	}
}

func TestRecordingStops(t *testing.T) {
	p, _ := NewPlan(testConfig())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b := matroska.NewBuffer(4 << 20)
	err := p.Encode(ctx, b, signals{}, func(v Progress) {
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
	if err = p.Encode(t.Context(), matroska.NewBuffer(4096), signals{}, nil); err == nil {
		t.Fatal("capacity ignored")
	}
	for _, breakIt := range []func(*Config){
		func(c *Config) { c.FPS.Den = 0 }, func(c *Config) { c.FPS.Num = 241 }, func(c *Config) { c.In = -1 }, func(c *Config) { c.Out = 0 }, func(c *Config) { c.Format.Width = 1 << 30 }, func(c *Config) { c.Format.Rate = 0 }, func(c *Config) { c.Out = 24 * 3600 * media.Second },
	} {
		c := testConfig()
		breakIt(&c)
		if _, err = NewPlan(c); err == nil {
			t.Fatal("accepted", c)
		}
	}
}

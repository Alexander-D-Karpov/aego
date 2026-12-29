//go:build aego_export_smoke && !js

package narrative

import (
	"errors"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/matroska"
)

func TestRecordedMinute(t *testing.T) {
	for _, rate := range []int{44100, 48000} {
		t.Run(strconv.Itoa(rate), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "counter.mkv")
			cmd := exec.CommandContext(t.Context(), "go", "run", "../../tools/mediaprobe/offline", "-rate", strconv.Itoa(rate), path)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("minute export: %v: %s", err, output)
			}
			t.Log(string(output))
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
			stat, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			m, err := matroska.Open(f, stat.Size())
			if err != nil {
				t.Fatal(err)
			}
			checkMinute(t, m, rate)
			playMinute(t, m, rate)
			t.Logf("%d Hz: 1800 frames, %d stereo pairs, 60 flashes, drift corrected, end reached", rate, m.Samples())
		})
	}
}

func checkMinute(t *testing.T, m *matroska.Movie, rate int) {
	t.Helper()
	format := matroska.Format{Width: 1280, Height: 720, Rate: rate, Channels: 2}
	if m.Format() != format || m.Frames() != 1800 || m.Duration() != 60*matroska.Second || m.Samples() != int64(rate)*60 {
		t.Fatal("recording format", m.Format(), m.Duration(), m.Frames(), m.Samples())
	}
	pcm := make([]int16, 2*(rate/30))
	for frame := range 1800 {
		pts := (int64(frame)*matroska.Second + 15) / 30
		if m.PTS(frame) != pts || m.FrameAt(pts) != frame || m.FrameAt(pts-1) != frame-1 {
			t.Fatal("bad frame index", frame, m.PTS(frame))
		}
		if n, err := m.ReadPCM(pcm, int64(frame*rate/30)); err != nil || n != rate/30 {
			t.Fatal("PCM", frame, n, err)
		}
		for i, v := range pcm {
			var want int16
			if frame%30 == 0 && i < 2 {
				want = [2]int16{18200, -15400}[i]
			}
			if v != want {
				t.Fatal("wrong stereo pulse", frame, i, v)
			}
		}
	}
	if n, err := m.ReadPCM(pcm, m.Samples()); n != 0 || !errors.Is(err, io.EOF) || m.FrameAt(m.Duration()) != -1 {
		t.Fatal("data past end of stream", n, err)
	}
}

func playMinute(t *testing.T, m *matroska.Movie, rate int) {
	t.Helper()
	first, err := m.Decode(0)
	if err != nil {
		t.Fatal(err)
	}
	poster := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range poster.Rect.Dy() {
		for x := range poster.Rect.Dx() {
			poster.Set(x, y, first.At(4*x, 4*y))
		}
	}
	s, a, h, id := worldWithVideo(t, m, poster)
	handle, err := s.PlayVideo(h, h, "Feed", id)
	if err != nil {
		t.Fatal(err)
	}
	waitPicture(t, s, h, 0)
	if !a.live || a.track.End != m.Samples() || a.track.Start != 0 || a.track.Rate != rate || a.track.Channels != 2 {
		t.Fatal("wrong soundtrack", a.track)
	}
	for frame := range m.Frames() {
		if frame > 0 {
			a.at = float64(frame)/30 - float64(a.track.Start)/float64(rate)
			presentSystem{}.Run(&engine.Context{World: s.world, Dt: 1.0 / 30})
			waitPicture(t, s, h, frame)
		}
		pic := s.movieSlot(videoTarget{h, "Feed"}).player.Picture()
		if pic.PTS != m.PTS(frame) || pic.Pixels == nil {
			t.Fatal("picture timing", frame, pic.PTS)
		}
		for bit := range 11 {
			if (pic.Pixels.RGBAAt(140+100*bit, 288).R > 128) != (frame&(1<<bit) != 0) {
				t.Fatal("wrong decoded frame", frame, bit)
			}
		}
		if (pic.Pixels.RGBAAt(512, 640).R > 200) != (frame%30 == 0) {
			t.Fatal("flash timing", frame)
		}
		if frame == 450 || frame == 1350 {
			sign := 1
			if frame == 1350 {
				sign = -1
			}
			voice := a.id
			a.at += float64(sign) * 0.04
			presentSystem{}.Run(&engine.Context{World: s.world})
			_, drift, ok := s.VideoState(h, handle)
			if !ok || drift != int64(sign)*40_000_000 || a.id != voice+1 || a.track.Start != int64(frame*rate/30) || !a.live || a.overlap {
				t.Fatal("audio resync", frame, drift, a)
			}
			presentSystem{}.Run(&engine.Context{World: s.world})
		}
		st, drift, ok := s.VideoState(h, handle)
		if !ok || st.Phase != matroska.Playing || st.Position != pic.PTS || drift != 0 || !a.live {
			t.Fatal("playback", frame, st, drift)
		}
	}
	presentSystem{}.Run(&engine.Context{World: s.world, Dt: 1.0 / 30})
	st, _, ok := s.VideoState(h, handle)
	if !ok || st.Phase != matroska.Ended || st.Position != m.Duration() || a.live || a.id != 3 || a.overlap {
		t.Fatal("end of stream", st, a)
	}
}

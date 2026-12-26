//go:build aego_story_profile

package audio

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"math"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/modules/audio/core/mix"
)

const videoHz = 24
const mediaRate = 48000

type mediaSource struct {
	poster []byte
	clip   *matroska.Clip
}

func (s mediaSource) Poster(context.Context) ([]byte, error) { return s.poster, nil }
func (s mediaSource) Open(context.Context) (*matroska.Clip, io.Closer, error) {
	return s.clip, nil, nil
}

func languageReel(t *testing.T, locale int) mediaSource {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "clip*.mkv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	const sec = 620
	w, err := matroska.NewWriter(f, matroska.Format{Width: 160, Height: 90, Rate: mediaRate, Channels: 1})
	if err != nil {
		t.Fatal(err)
	}
	var frames [videoHz]matroska.EncodedPicture
	var poster bytes.Buffer
	for i := range frames {
		pic := image.NewRGBA(image.Rect(0, 0, 160, 90))
		for x := 0; x < len(pic.Pix); x += 4 {
			pic.Pix[x] = byte(20 + locale*180)
			pic.Pix[x+1] = byte(i * 8)
			pic.Pix[x+3] = 255
		}
		if err := frames[i].Encode(pic); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := jpeg.Encode(&poster, pic, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	samples := make([]int16, mediaRate/videoHz)
	for i := range samples {
		samples[i] = int16(1000 + 1000*locale + i%33)
	}
	for i := range sec * videoHz {
		if err := w.WritePicture(int64(i)*matroska.Second/videoHz, &frames[i%videoHz]); err != nil {
			t.Fatal(err)
		}
		if err := w.Audio(samples); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(sec * matroska.Second); err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	movie, err := matroska.Open(f, info.Size())
	if err != nil {
		t.Fatal(err)
	}
	if movie.Frames() != sec*videoHz || movie.Samples() != sec*mediaRate {
		t.Fatal("short clip")
	}
	t.Logf("locale=%d cold_ns=%d bytes=%d frames=%d", locale, time.Since(start), info.Size(), movie.Frames())
	return mediaSource{poster.Bytes(), &matroska.Clip{Movie: movie, Out: movie.Duration()}}
}

type pcmWindow struct {
	cinematic.PCM
	read atomic.Int64
}

func (w *pcmWindow) ReadPCM(dst []int16, start int64) (int, error) {
	n, err := w.PCM.ReadPCM(dst, start)
	w.read.Store(start + int64(n))
	return n, err
}

func TestTenMinutesOfMedia(t *testing.T) {
	lang := [2]mediaSource{languageReel(t, 0), languageReel(t, 1)}
	s, mx, _ := scoreFixture(t)
	if !s.Stem("drums", true, 0) {
		t.Fatal("no drum stem")
	}
	stems := s.score.current.ids
	if len(stems) != 2 {
		t.Fatal("no score")
	}
	var player matroska.Player
	defer player.Close()
	var blocks, maxReady, maxFlight, voices int
	var firstHeap, peakHeap uint64
	var peakImage, maxAhead, peakDrift int64
	var out [512 * 2]float32
	var voice uint64
	mixBlock := func() {
		mx.Mix(out[:])
		for {
			e, ok := mx.Events().Pop()
			if !ok {
				break
			}
			if e.Kind == mix.EvStarved {
				t.Fatal("starved", blocks)
			}
			s.onEvent(e)
		}
	}
	wait := func() {
		deadline := time.Now().Add(2 * time.Second)
		for {
			st := player.Poll()
			p := player.Profile()
			maxReady = max(maxReady, p.Ready)
			maxFlight = max(maxFlight, p.InFlight)
			peakImage = max(peakImage, p.ImageBytes)
			if st.Err != nil {
				t.Fatal(st.Err)
			}
			if st.Phase == matroska.Playing && player.Picture().Index >= 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("decode", st)
			}
			runtime.Gosched()
		}
	}
	// Alternating takes are the two localized versions of the same timeline.
	for segment := range 20 {
		locale := segment % 2
		src := lang[locale]
		if err := player.Prepare(context.Background(), src, 2*time.Second); err != nil || !player.Play() {
			t.Fatal("prepare", err)
		}
		wait()
		start := int64(segment*199%585) * mediaRate
		clock := func(samples int64) int64 { return (samples*matroska.Second + mediaRate/2) / mediaRate }
		before := time.Now()
		if !player.SeekNS(clock(start)) {
			t.Fatal("seek")
		}
		wait()
		latency := time.Since(before)
		window := &pcmWindow{PCM: src.clip.Movie}
		voice = s.PlayVideoSound(cinematic.AudioTrack{Reader: window, Rate: mediaRate, Channels: 1, Start: start, End: src.clip.Samples(), Gain: .5})
		if voice == 0 {
			t.Fatal("voice")
		}
		var localMax int64
		for i := range 30*mediaRate/512 + segment%2 {
			used := int64(i) * 512
			until := time.Now().Add(2 * time.Second)
			for window.read.Load() < start+used+4096 {
				if time.Now().After(until) {
					t.Fatal("decoder stalled", segment, i, window.read.Load())
				}
				runtime.Gosched()
			}
			maxAhead = max(maxAhead, window.read.Load()-start-used)
			mixBlock()
			blocks++
			n := mx.Active()
			voices = max(voices, n)
			if n != 3 || mx.Position(stems[0]) != mx.Position(stems[1]) {
				t.Fatal("stem/voice mismatch", blocks, n)
			}
			player.Advance(clock(used+512) - clock(used))
			wait()
			pic := player.Picture()
			if pic.Index != src.clip.FrameAt(clock(start+used+512)) || pic.Pixels == nil || (pic.Pixels.Pix[0] > 100) != (locale == 1) {
				t.Fatal("stale picture", segment, i, pic.Index)
			}
			audio, ok := s.VideoSoundPosition(voice)
			if !ok {
				t.Fatal("missing voice")
			}
			drift := int64(math.Round(audio*matroska.Second)) + clock(start) - player.Status().Position
			localMax = max(localMax, drift, -drift)
		}
		peakDrift = max(peakDrift, localMax)
		s.StopVideoSound(voice)
		player.Close()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		if segment == 0 {
			firstHeap = m.HeapAlloc
		}
		peakHeap = max(peakHeap, m.HeapAlloc)
		t.Logf("media segment=%d locale=%d seek_ns=%d max_drift_ns=%d heap=%d ahead=%d", segment, locale, latency, localMax, m.HeapAlloc, maxAhead)
	}
	mixBlock()
	if mx.Active() != 2 || blocks*512 != 600*mediaRate || mx.Events().Dropped() != 0 || peakHeap > firstHeap+8<<20 || peakDrift > matroska.Second/mediaRate || peakImage > 160*90*4*2 || maxReady > 1 || maxFlight > 1 || maxAhead > 16384+2048+512*2 {
		t.Fatalf("profile blocks=%d voices=%d heap=%d..%d image=%d ahead=%d ready=%d flight=%d drift=%d", blocks, mx.Active(), firstHeap, peakHeap, peakImage, maxAhead, maxReady, maxFlight, peakDrift)
	}
	t.Logf("audio_frames=%d peak_voices=%d max_lead_samples=%d peak_image=%d ready=%d in_flight=%d peak_heap=%d drift_ns=%d", blocks*512, voices, maxAhead, peakImage, maxReady, maxFlight, peakHeap, peakDrift)
}

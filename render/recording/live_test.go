package recording

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"io"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/capture"
	"go.akarpov.ru/aego/format/matroska"
)

type tone struct {
	frame   int64
	stopped atomic.Bool
}

func (*tone) SampleRate() int   { return 48000 }
func (f *tone) Stop()           { f.stopped.Store(true) }
func (f *tone) Discard(n int64) { f.frame += n }
func (f *tone) Read(p []float32) int {
	for i := 0; i < len(p); i += 2 {
		if f.frame%48000 == 0 {
			p[i], p[i+1] = .25, -.5
		} else {
			p[i], p[i+1] = 0, 0
		}
		f.frame++
	}
	return 0
}

func preset() capture.Config {
	return capture.Config{Format: matroska.Format{Width: 32, Height: 18, Channels: 2, Rate: 48000}, FPS: media.Rate{Num: 30, Den: 1}, Out: 10 * media.Second}
}
func paint(img *image.RGBA) error { img.SetRGBA(0, 0, color.RGBA{255, 255, 255, 255}); return nil }
func wait(t *testing.T, r *Live) Status {
	t.Helper()
	select {
	case <-time.After(10 * time.Second):
		t.Fatal("writer stuck")
	case <-r.Done():
	}
	return r.Status()
}
func checkMovie(t *testing.T, b *matroska.Buffer) *matroska.Movie {
	t.Helper()
	m, err := matroska.Open(bytes.NewReader(b.Bytes()), int64(len(b.Bytes())))
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func TestLivePauseTrimsAudioAndPicture(t *testing.T) {
	a := &tone{}
	b := matroska.NewBuffer(2 << 20)
	zero := 3 * time.Second
	r, err := Start(t.Context(), b, preset(), a, zero)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Cancel()
	if err = r.Capture(zero, paint); err != nil {
		t.Fatal(err)
	}
	if err = r.Pause(zero+200*time.Millisecond, true); err != nil {
		t.Fatal(err)
	}
	if err = r.Capture(zero+500*time.Millisecond, func(*image.RGBA) error { t.Fatal("paused read"); return nil }); err != nil {
		t.Fatal(err)
	}
	if r.Status().Duration != 200*time.Millisecond {
		t.Fatal(r.Status())
	}
	if err = r.Pause(zero+time.Second, false); err != nil {
		t.Fatal(err)
	}
	if err = r.Capture(zero+time.Second, paint); err != nil {
		t.Fatal(err)
	}
	if err = r.Stop(zero + 1100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	st := wait(t, r)
	if !a.stopped.Load() || st.Err != nil || st.Duration != 300*time.Millisecond || st.Frames != 2 || st.SilentSamples != 0 || st.Bytes != int64(len(b.Bytes())) {
		t.Fatal(st)
	}
	m := checkMovie(t, b)
	if m.PTS(1) != 200000000 || m.Samples() != 14400 || m.Duration() != 300000000 {
		t.Fatal(m.PTS(1), m.Samples(), m.Duration())
	}
	data := make([]int16, 28800)
	if _, err = m.ReadPCM(data, 0); err != nil {
		t.Fatal(err)
	}
	for i, s := range data {
		expected := int16(0)
		switch i {
		case 0, 19200:
			expected = 8192
		case 1, 19201:
			expected = -16384
		}
		if s != expected {
			t.Fatal(i, s, expected)
		}
	}
}

type blockedWriter struct {
	*matroska.Buffer
	resume chan struct{}
}

func (w blockedWriter) Write(p []byte) (int, error) {
	<-w.resume
	return w.Buffer.Write(p)
}

type pulseCounter struct{}

func counterImage(img *image.RGBA, frame int) {
	for i := 0; i < len(img.Pix); i += 4 {
		value := byte(32 + frame)
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = value, value, value, 255
	}
}
func (pulseCounter) Render(_ context.Context, row capture.Frame, img *image.RGBA, pcm []int16) error {
	counterImage(img, row.Index)
	if row.FirstSample%48000 == 0 {
		pcm[0], pcm[1] = 8192, -16384
	}
	return nil
}

func TestPressurePreservesEnd(t *testing.T) {
	w := blockedWriter{matroska.NewBuffer(4 << 20), make(chan struct{})}
	a := &tone{}
	cfg := preset()
	cfg.Out = 4 * media.Second
	r, err := Start(t.Context(), w, cfg, a, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Cancel()
	// A 32×18 frame can finish within one clock tick on Windows.
	const interval = 7 * time.Microsecond
	r.since = func(time.Time) time.Duration { return interval }
	reads := 0
	for i := range 241 {
		err = r.Capture(time.Second*time.Duration(i)/60, func(img *image.RGBA) error { reads++; counterImage(img, i/2); return nil })
		if i == 240 && errors.Is(err, ErrStopped) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	close(w.resume)
	st := wait(t, r)
	if st.Err != nil || reads != frameBuffers || st.Frames+st.Dropped != 120 || st.SilentSamples < 100000 || st.Peak > frameBuffers+audioBuffers {
		t.Fatal(st, reads)
	}
	m := checkMovie(t, w.Buffer)
	if m.Duration() != 4*matroska.Second || m.Samples() != 192000 || m.Frames() != frameBuffers {
		t.Fatal(m.Duration(), m.Samples(), m.Frames())
	}
	if st.TotalEncode != interval*time.Duration(st.Frames) || st.MaxEncode != interval || st.LastEncode != interval ||
		st.TotalReadback != interval*time.Duration(reads) || st.MaxReadback != interval {
		t.Fatalf("unexpected frame timings: %+v", st)
	}
	plan, err := capture.NewPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	dst := matroska.NewBuffer(4 << 20)
	if err = plan.Encode(t.Context(), dst, pulseCounter{}, nil); err != nil {
		t.Fatal(err)
	}
	offline := checkMovie(t, dst)
	if offline.Frames() != 120 || offline.Duration() != m.Duration() || offline.Samples() != m.Samples() {
		t.Fatal("offline gaps", offline.Frames(), offline.Duration(), offline.Samples())
	}
	for i := range offline.Frames() {
		row, err := plan.Frame(i)
		if err != nil || offline.PTS(i) != row.PTS {
			t.Fatal(i, row, err)
		}
		img, err := offline.Decode(i)
		if err != nil {
			t.Fatal(err)
		}
		red, _, _, _ := img.At(5, 5).RGBA()
		if n := int(red>>8) - 32 - i; n < -1 || n > 1 {
			t.Fatal("wrong offline image", i, red>>8)
		}
		if i < m.Frames() {
			live, err := m.Decode(i)
			if err != nil || m.PTS(i) != row.PTS || live.At(5, 5) != img.At(5, 5) {
				t.Fatal("live/offline mismatch", i, err)
			}
		}
		var samples [3200]int16
		if n, err := offline.ReadPCM(samples[:], row.FirstSample); err != nil || n != 1600 {
			t.Fatal("missing PCM", n, err)
		}
		var want [3200]int16
		if i%30 == 0 {
			want[0], want[1] = 8192, -16384
		}
		if samples != want {
			t.Fatal("wrong pulse", i)
		}
	}
	t.Log("bounded capture queue, dropped frames counted, end preserved")
}
func TestLifecycle(t *testing.T) {
	for range 5 {
		b := matroska.NewBuffer(1 << 20)
		r, err := Start(t.Context(), b, preset(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err = r.Stop(0); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(wait(t, r).Err, ErrEmpty) {
			t.Fatal(r.Status())
		}
	}
	w := blockedWriter{matroska.NewBuffer(1 << 20), make(chan struct{})}
	r, err := Start(t.Context(), w, preset(), nil, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.Capture(0, paint) != ErrClock {
		t.Fatal("time reversal")
	}
	if err = r.Capture(time.Second, paint); err != nil {
		t.Fatal(err)
	}
	if err = r.Stop(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	r.Cancel()
	close(w.resume)
	if !errors.Is(wait(t, r).Err, context.Canceled) {
		t.Fatal(r.Status())
	}
}
func TestDeviceUnavailableAndNoAudio(t *testing.T) {
	for _, sound := range []bool{true, false} {
		cfg := preset()
		if !sound {
			cfg.Format.Channels, cfg.Format.Rate = 0, 0
		}
		b := matroska.NewBuffer(1 << 20)
		r, err := Start(t.Context(), b, cfg, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err = r.Capture(0, paint); err != nil {
			t.Fatal(err)
		}
		if err = r.Stop(time.Second); err != nil {
			t.Fatal(err)
		}
		if st := wait(t, r); st.Err != nil || st.SilentSamples != int64(cfg.Format.Rate) {
			t.Fatal(st)
		}
		m := checkMovie(t, b)
		if m.Samples() != int64(cfg.Format.Rate) {
			t.Fatal(m.Samples())
		}
		if sound {
			data := make([]int16, 96000)
			if _, err = m.ReadPCM(data, 0); err != nil || slices.ContainsFunc(data, func(n int16) bool { return n != 0 }) {
				t.Fatal(err, "unexpected audio")
			}
		}
	}
}

type shortFile struct{ *matroska.Buffer }

func (s shortFile) Write(p []byte) (int, error) { return 0, io.ErrShortWrite }
func TestDeviceWriteError(t *testing.T) {
	a := &tone{}
	r, err := Start(t.Context(), shortFile{matroska.NewBuffer(512)}, preset(), a, 0)
	if err != nil {
		t.Fatal(err)
	}
	if st := wait(t, r); !errors.Is(st.Err, io.ErrShortWrite) || !a.stopped.Load() {
		t.Fatal(st)
	}
}

func TestFinalGapIsCounted(t *testing.T) {
	for _, d := range []time.Duration{time.Second, time.Second + time.Nanosecond, 10 * time.Second} {
		cfg := preset()
		buf := matroska.NewBuffer(4 << 20)
		r, err := Start(t.Context(), buf, cfg, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Capture(0, paint); err != nil {
			t.Fatal(err)
		}
		if err := r.Stop(d); err != nil {
			t.Fatal(err)
		}
		st := wait(t, r)
		expected := (int64(d)*30 + 1e9 - 1) / 1e9
		if st.Err != nil || st.Frames != 1 || st.Dropped != expected-1 {
			t.Fatalf("stop at %v, expected %d slots, got %+v", d, expected, st)
		}
	}
}

func TestCompressedFramesKeepSubmissionOrder(t *testing.T) {
	cfg := preset()
	cfg.Format.Channels, cfg.Format.Rate = 0, 0
	buf := matroska.NewBuffer(4 << 20)
	r, err := Start(t.Context(), buf, cfg, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Cancel()
	for i := range frameBuffers {
		if err := r.Capture(time.Duration(i)*34*time.Millisecond, func(img *image.RGBA) error {
			for j := range img.Pix {
				img.Pix[j] = byte(40 + 80*i)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Stop(100 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if st := wait(t, r); st.Frames != 3 || st.Dropped != 0 || st.Err != nil {
		t.Fatal(st)
	}
	m := checkMovie(t, buf)
	for i := range frameBuffers {
		img, err := m.Decode(i)
		if err != nil {
			t.Fatal(err)
		}
		got, _, _, _ := img.At(0, 0).RGBA()
		if n := int(got>>8) - 40 - 80*i; n < -1 || n > 1 {
			t.Fatalf("frame %d has intensity %d", i, got>>8)
		}
	}
}

func TestFastRenderDoesNotStarveDeviceBlocks(t *testing.T) {
	for _, pause := range []bool{false, true} {
		b := matroska.NewBuffer(4 << 20)
		m := &callbackFeed{}
		r, err := Start(t.Context(), b, preset(), m, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Cancel()
		for ms := 0; ms <= 200; ms++ {
			if ms%10 == 0 {
				m.ready = int64(ms * 48)
			}
			at := time.Duration(ms) * time.Millisecond
			if pause && (ms == 70 || ms == 100) {
				if err := r.Pause(at, ms == 70); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Capture(at, paint); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Stop(200 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if st := wait(t, r); st.Err != nil || st.SilentSamples != 0 || st.Peak > 12 {
			t.Fatal(pause, st)
		}
		movie := checkMovie(t, b)
		want := int64(9600)
		if pause {
			want -= 1440
		}
		if movie.Samples() != want {
			t.Fatal(movie.Samples(), want)
		}
	}
}

type callbackFeed struct {
	tone
	ready int64
}

func (f *callbackFeed) Read(dst []float32) int {
	n := int(min(int64(len(dst)/2), max(0, f.ready-f.frame)))
	f.tone.Read(dst[:2*n])
	f.frame += int64(len(dst)/2 - n)
	clear(dst[2*n:])
	return len(dst)/2 - n
}

type delayedMix struct {
	tone
	ready  atomic.Bool
	polled chan struct{}
}

func (f *delayedMix) ReadyPCM(n int) bool {
	if n > 0 {
		select {
		case f.polled <- struct{}{}:
		default:
		}
	}
	return f.ready.Load()
}

func (f *delayedMix) Read(p []float32) int {
	if !f.ready.Load() {
		clear(p)
		return len(p) / 2
	}
	for i := range p {
		p[i] = .25
	}
	return 0
}

func TestLiveWaitsForLastCallbackOffRenderThread(t *testing.T) {
	for _, mode := range []string{"stop", "limit", "absent", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			f := &delayedMix{polled: make(chan struct{}, 1)}
			b := matroska.NewBuffer(1 << 20)
			cfg := preset()
			cfg.Out = media.Second / 30
			r, err := Start(t.Context(), b, cfg, f, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Cancel()
			if err := r.Capture(0, paint); err != nil {
				t.Fatal(err)
			}
			want := int64(480)
			switch mode {
			case "limit":
				if err := r.Capture(time.Second, paint); err != ErrStopped {
					t.Fatal(err)
				}
				want = 1600
			default:
				if err := r.Stop(10 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-f.polled:
			case <-r.Done():
				t.Fatal("did not wait for final callback", r.Status())
			case <-time.After(time.Second):
				t.Fatal("writer stuck")
			}
			switch mode {
			case "cancel":
				r.Cancel()
				if !errors.Is(wait(t, r).Err, context.Canceled) {
					t.Fatal(r.Status())
				}
				return
			case "absent":
				if st := wait(t, r); st.Err != nil || st.SilentSamples != want {
					t.Fatal(st)
				}
				return
			}
			f.ready.Store(true)
			if st := wait(t, r); st.Err != nil || st.SilentSamples != 0 || !f.stopped.Load() {
				t.Fatal(st)
			}
			m := checkMovie(t, b)
			var last [2]int16
			if _, err = m.ReadPCM(last[:], want-1); err != nil || last != [2]int16{8192, 8192} || m.Samples() != want {
				t.Fatal(last, err, m.Samples())
			}
		})
	}
}

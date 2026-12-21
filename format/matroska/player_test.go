package matroska

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"io"
	"testing"
	"time"
)

type fixtureSource struct {
	clip   *Clip
	poster []byte
	block  chan struct{}
	opened chan struct{}
	closed chan struct{}
	err    error
}

func (s *fixtureSource) Poster(context.Context) ([]byte, error) { return s.poster, nil }
func (s *fixtureSource) Open(context.Context) (*Clip, io.Closer, error) {
	close(s.opened)
	if s.block != nil {
		<-s.block
	}
	return s.clip, s, s.err
}
func (s *fixtureSource) Close() error { close(s.closed); return nil }

func fixturePlayer(t *testing.T) *fixtureSource {
	t.Helper()
	data := testClip(t)
	m, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	pic, err := m.Decode(2)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&b, pic, nil); err != nil {
		t.Fatal(err)
	}
	return &fixtureSource{clip: &Clip{Movie: m, In: 10_000_000, Out: m.Duration(), Poster: 2}, poster: b.Bytes(), opened: make(chan struct{}), closed: make(chan struct{})}
}
func pollPhase(t *testing.T, p *Player, want Phase) {
	t.Helper()
	end := time.Now().Add(4 * time.Second)
	for {
		s := p.Poll()
		if s.Phase == want {
			return
		}
		if s.Err != nil || time.Now().After(end) {
			t.Fatal(want, s)
		}
		time.Sleep(time.Millisecond)
	}
}
func awaitSignal(t *testing.T, ch chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(4 * time.Second):
		t.Fatal("worker did not finish")
	}
}
func TestPlayerFollowsPTSAndLastSeek(t *testing.T) {
	src := fixturePlayer(t)
	var p Player
	defer p.Close()
	if err := p.Prepare(t.Context(), src, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	pollPhase(t, &p, Ready)
	if p.Picture().Index != 0 || p.Status().Duration != 130_000_000 || !p.Play() {
		t.Fatal(p.Status())
	}
	p.Advance(29_999_999)
	if p.Status().Phase != Playing || p.Picture().Index != 0 {
		t.Fatal("early change")
	}
	p.Advance(1)
	pollPhase(t, &p, Playing)
	if p.Picture().Index != 1 || p.Picture().PTS != 40_000_000 {
		t.Fatal("VFR", p.Picture())
	}
	p.Pause()
	p.Advance(100_000_000)
	if p.Status().Position != 30_000_000 || p.Status().Phase != Paused {
		t.Fatal("pause", p.Status())
	}
	if p.SeekNS(-1) || p.SeekNS(p.Status().Duration) || !p.SeekNS(0) || !p.SeekNS(111_000_000) || p.Picture().Pixels != nil {
		t.Fatal("seek")
	}
	pollPhase(t, &p, Paused)
	if p.Picture().Index != 2 || p.Picture().PTS != 100_000_000 {
		t.Fatal("stale", p.Picture())
	}
	if _, _, b, _ := p.Picture().Pixels.At(0, 0).RGBA(); b < 60000 {
		t.Fatal("blue channel", b)
	}
	p.Play()
	p.Advance(19_000_000)
	pollPhase(t, &p, Ended)
	if p.Status().Position != p.Status().Duration || !p.Play() {
		t.Fatal(p.Status())
	}
	pollPhase(t, &p, Playing)
	if p.Picture().Index != 0 || p.Status().Position != 0 {
		t.Fatal("replay")
	}
	p.Advance(120_000_000)
	pollPhase(t, &p, Playing)
	if p.Status().Skipped != 1 {
		t.Fatal("late frames", p.Status())
	}
	p.Stop()
	awaitSignal(t, src.closed)
	if p.Play() || p.Poll().Phase != Stopped || p.Picture().Pixels != nil || p.Clip() != nil {
		t.Fatal("stop")
	}
}
func TestPlayerReplacementWhileOpening(t *testing.T) {
	old, next := fixturePlayer(t), fixturePlayer(t)
	old.block = make(chan struct{})
	next.clip.Loop = true
	var p Player
	defer p.Close()
	if err := p.Prepare(t.Context(), old, time.Second); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, old.opened)
	if p.Poll().Phase != Preparing || p.Picture().Pixels == nil || p.Picture().Index != -1 {
		t.Fatal("poster")
	}
	if err := p.Prepare(t.Context(), next, time.Second); err != nil {
		t.Fatal(err)
	}
	close(old.block)
	awaitSignal(t, old.closed)
	p.Play()
	pollPhase(t, &p, Playing)
	if p.Clip() != next.clip {
		t.Fatal("replaced by stale reader")
	}
	p.Advance(p.Status().Duration*50 + 31_000_000)
	pollPhase(t, &p, Playing)
	if p.Picture().Index != 1 || p.Status().Position != 31_000_000 {
		t.Fatal("loop", p.Status())
	}
	p.Close()
	awaitSignal(t, next.closed)
	if p.Poll().Phase != Released || p.Picture().Pixels != nil {
		t.Fatal("close")
	}
}
func TestPlayerTimeoutAndRetry(t *testing.T) {
	var p Player
	defer p.Close()
	src := fixturePlayer(t)
	src.block = make(chan struct{})
	if err := p.Prepare(t.Context(), src, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, src.opened)
	pollPhase(t, &p, Failed)
	if !errors.Is(p.Status().Err, context.DeadlineExceeded) {
		t.Fatal(p.Status())
	}
	close(src.block)
	awaitSignal(t, src.closed)
	bad := fixturePlayer(t)
	bad.err = io.ErrUnexpectedEOF
	if err := p.Prepare(t.Context(), bad, time.Second); err != nil {
		t.Fatal(err)
	}
	pollPhase(t, &p, Failed)
	if !errors.Is(p.Status().Err, io.ErrUnexpectedEOF) {
		t.Fatal(p.Status())
	}
	if pic := p.Picture(); pic.Pixels == nil || pic.Index != -1 || p.Clip() != nil || p.Play() || p.Profile().InFlight != 0 {
		t.Fatal("failed movie did not retain only the poster", pic, p.Status())
	} else if _, _, blue, _ := pic.Pixels.At(0, 0).RGBA(); blue < 60000 {
		t.Fatal("incorrect fallback poster", blue)
	}
	p.Close()
	if p.Picture().Pixels != nil || p.Profile().ImageBytes != 0 {
		t.Fatal("poster retained after close")
	}
	if err := p.Prepare(t.Context(), fixturePlayer(t), time.Second); err != nil {
		t.Fatal(err)
	}
	pollPhase(t, &p, Ready)
}

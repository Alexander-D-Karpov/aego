package narrative

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"testing"
	"time"

	"aego/asset"
	"aego/contracts/cinematic"
	"aego/contracts/persistence"
	"aego/core/ids"
	"aego/engine"
	"aego/format/matroska"
	"aego/format/sequence"
	"aego/scene"
	"aego/schema"
)

type testReel struct {
	movieFixture
	index  *matroska.Movie
	poster []byte
	id     ids.AssetID
}
type screenProbe struct{ Player int }

func (r *testReel) Size() int64                            { return int64(len(r.poster)) }
func (r *testReel) Poster(context.Context) ([]byte, error) { return r.poster, nil }
func (r *testReel) Open(context.Context) (*matroska.Clip, io.Closer, error) {
	return &matroska.Clip{Movie: r.index, Out: r.index.Duration()}, nil, nil
}
func (r *testReel) Video(id ids.AssetID) (asset.VideoSource, error) {
	if r.id != id {
		return nil, errors.New("unexpected clip")
	}
	return r, nil
}

type trackProbe struct {
	id      uint64
	track   cinematic.AudioTrack
	at      float64
	live    bool
	overlap bool
}

func (p *trackProbe) PlayVideoSound(track cinematic.AudioTrack) uint64 {
	if p.live {
		p.overlap = true
	}
	p.id++
	p.live = true
	p.at = 0
	p.track = track
	return p.id
}
func (p *trackProbe) VideoSoundPosition(id uint64) (float64, bool) { return p.at, p.live && p.id == id }
func (p *trackProbe) VideoSoundGain(id uint64, gain float32) {
	if p.id == id {
		p.track.Gain = gain
	}
}
func (p *trackProbe) StopVideoSound(id uint64) {
	if p.id == id {
		p.live = false
	}
}

func videoWorld(t *testing.T) (*Service, *trackProbe, scene.NodeHandle, ids.AssetID) {
	t.Helper()
	b := matroska.NewBuffer(1 << 20)
	w, err := matroska.NewWriter(b, matroska.Format{Width: 24, Height: 16, Channels: 1, Rate: 48000})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 24, 16))
	for i := range 30 {
		for j := 0; j < len(img.Pix); j += 4 {
			img.Pix[j] = byte(i * 8)
			img.Pix[j+3] = 255
		}
		if err := w.Frame(int64(i)*matroska.Second/30, img); err != nil {
			t.Fatal(err)
		}
		pcm := make([]int16, 1600)
		pcm[0] = int16(i + 1)
		if err := w.Audio(pcm); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(matroska.Second); err != nil {
		t.Fatal(err)
	}
	m, err := matroska.Open(bytes.NewReader(b.Bytes()), int64(len(b.Bytes())))
	if err != nil {
		t.Fatal(err)
	}
	var poster bytes.Buffer
	if err := jpeg.Encode(&poster, img, nil); err != nil {
		t.Fatal(err)
	}
	id := ids.NewAssetID()
	raw := fmt.Sprintf("sequence version=1 {duration=70560000 fps=30\n role id=\"Panel\" {kind=\"screen\"}\n track id=\"Film\" {kind=\"video\" role=\"Panel\" property=\"Feed\"\n clip id=\"Gate\" {asset=asset(%q) start=0 end=70560000}\n}\n}", id.String())
	program, err := sequence.Parse([]byte(raw), "movie")
	if err != nil {
		t.Fatal(err)
	}
	r := &testReel{movieFixture: movieFixture{movie: program.Binary()}, id: id, index: m, poster: poster.Bytes()}
	types := scene.NewTypes(schema.NewRegistry())
	if err := scene.RegisterComponent[screenProbe](types, schema.Name("gameui.UIRoot")); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	sc := scene.New(types, r, scene.Options{})
	h := sc.Create(sc.Root(), "root")
	scene.Add[screenProbe](sc, h)
	sc.Flush()
	world := engine.NewWorld("gate")
	world.SetService(persistence.ServiceID, &scriptFacts{})
	a := &trackProbe{}
	world.SetView(cinematic.SoundID, cinematic.Sound(a))
	s := &Service{world: world, sc: sc, module: New()}
	world.SetService(ServiceID, s)
	t.Cleanup(s.resetPresentation)
	return s, a, h, id
}

func waitPicture(t *testing.T, s *Service, h scene.NodeHandle, frame int) {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	for {
		presentSystem{}.Run(&engine.Context{World: s.world})
		v := s.movieSlot(videoTarget{h, "Feed"})
		if v == nil || v.fault != nil || v.player.Status().Err != nil {
			t.Fatal("decoder error", v)
		}
		if v.player.Picture().Index == frame {
			return
		}
		if time.Now().After(end) {
			t.Fatal("missing picture", frame, v.player.Status(), v.player.Picture().Index)
		}
		time.Sleep(time.Millisecond)
	}
}
func TestVideoSeekPauseAndRelease(t *testing.T) {
	s, a, h, id := videoWorld(t)
	handle, err := s.PlayVideo(h, h, "Feed", id)
	if err != nil {
		t.Fatal(err)
	}
	waitPicture(t, s, h, 0)
	stats := s.Profile()
	if len(stats.Videos) != 1 || stats.Videos[0].Element != "Feed" || stats.Videos[0].Player.ImageBytes <= 0 || stats.Videos[0].Player.Bytes <= 0 || stats.Videos[0].Player.Position != 0 {
		t.Fatalf("movie profile %+v", stats)
	}
	if !a.live || a.track.Start != 0 {
		t.Fatal("no soundtrack")
	}
	if _, err := s.PlayVideo(h, h, "Feed", ids.NewAssetID()); err == nil || !a.live {
		t.Fatal("invalid replacement stole playback")
	}
	for i := 1; i < 30; i++ {
		a.at = float64(i) / 30
		presentSystem{}.Run(&engine.Context{World: s.world, Dt: 1.0 / 30})
		waitPicture(t, s, h, i)
		st, drift, ok := s.VideoState(h, handle)
		if !ok || drift > 1 || drift < -1 || st.Position != int64(float64(i)*matroska.Second/30+.5) {
			t.Fatal("clock", i, drift, st)
		}
		var sample [1]int16
		if _, err := a.track.Reader.ReadPCM(sample[:], int64(i)*1600); err != nil || sample[0] != int16(i+1) {
			t.Fatal("wrong pulse", i, sample, err)
		}
	}
	if a.id != 1 || !s.ControlVideo(h, handle, "seek", 100_000_000) || a.live || !s.ControlVideo(h, handle, "seek", 500_000_000) {
		t.Fatal("seek")
	}
	waitPicture(t, s, h, 15)
	if a.track.Start != 24000 || !a.live || a.overlap {
		t.Fatal("wrong audio offset", a)
	}
	if !s.ControlVideo(h, handle, "pause", 0) || a.live || !s.ControlVideo(h, handle, "play", 0) {
		t.Fatal("pause")
	}
	waitPicture(t, s, h, 15)
	if !s.ControlVideo(h, handle, "volume", 0) {
		t.Fatal("volume")
	}
	waitPicture(t, s, h, 15)
	if a.track.Gain != 0 {
		t.Fatal("unmuted")
	}
	if !s.ControlVideo(h, handle, "stop", 0) || a.live {
		t.Fatal("stop")
	}
	if img, _ := s.VideoFrame(h, "Feed"); img != nil {
		t.Fatal("stale surface")
	}
	if !s.ControlVideo(h, handle, "retry", 0) {
		t.Fatal("retry")
	}
	waitPicture(t, s, h, 0)
	if !s.ControlVideo(h, handle, "release", 0) || a.live || s.ControlVideo(h, handle, "play", 0) {
		t.Fatal("stale handle")
	}
}

func TestSequenceVideoBindsAndSkips(t *testing.T) {
	s, a, h, _ := videoWorld(t)
	run, err := s.PlaySequence(h, ids.NewAssetID(), "gate", "1", []Binding{{Role: "Panel", Target: h}})
	if err != nil {
		t.Fatal(err)
	}
	waitPicture(t, s, h, 0)
	s.stepSequences(.5)
	waitPicture(t, s, h, 15)
	if img, alpha := s.VideoFrame(h, "Feed"); img == nil || alpha != 1 || a.track.Start != 24000 {
		t.Fatal("timeline position", alpha, a)
	}
	if !s.ControlSequence(h, run, 0, "skip", "") {
		t.Fatal("skip")
	}
	s.stepSequences(1.0 / 60)
	presentSystem{}.Run(&engine.Context{World: s.world})
	if img, _ := s.VideoFrame(h, "Feed"); img != nil || a.live || a.overlap {
		t.Fatal("skip left a picture or voice")
	}
}

package narrative

import (
	"context"
	"errors"
	"image"
	"math"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/matroska"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/scene"
)

const videoLimit = 4
const videoTimeout = 15 * time.Second

type videoTarget struct {
	root scene.NodeHandle
	name string
}
type movieRequest struct {
	mute     bool
	target   videoTarget
	asset    ids.AssetID
	run      int64
	clip     string
	position int64
	alpha    float32
	paused   bool
}
type movieSlot struct {
	movieRequest
	id       int64
	owner    scene.NodeHandle
	source   ids.AssetID
	player   matroska.Player
	fault    error
	volume   float32
	voice    uint64
	anchor   int64
	drift    int64
	fraction float64
}

type movieDeck struct {
	next     int64
	slots    [videoLimit]movieSlot
	requests [videoLimit]movieRequest
	count    int
}

func (s *Service) beginMovies() { s.movies.count = 0 }

func (s *Service) requestMovie(x *performanceSlot, root scene.NodeHandle, v sequence.Sample) {
	if !enabledRole(s.sc, root) {
		return
	}
	ns, err := media.Rescale(int64(v.Source), matroska.Second, int64(media.Second))
	if err != nil {
		return
	}
	target := videoTarget{root, v.Property}
	r := movieRequest{mute: v.MuteVideo, target: target, asset: v.Asset, run: x.id, clip: v.Clip, position: ns, alpha: v.Weight, paused: x.paused || x.token != 0}
	m := &s.movies
	for i := range m.count {
		if m.requests[i].target == target {
			m.requests[i] = r
			return
		}
	}
	if m.count < len(m.requests) {
		m.requests[m.count] = r
		m.count++
	}
}

func (s *Service) localizedMedia(id ids.AssetID) ids.AssetID {
	if l, ok := engine.ServiceOf[localization.Media](s.world, localization.ServiceID); ok {
		return l.Media(id)
	}
	return id
}

func (s *Service) openMovie(v *movieSlot, id ids.AssetID) error {
	v.source = id
	res, ok := s.sc.Resolver().(asset.VideoResolver)
	if !ok {
		return errors.New("video: no video resolver on this world")
	}
	src, err := res.Video(id)
	if err != nil {
		return err
	}
	return v.player.Prepare(context.Background(), src, videoTimeout)
}

func (s *Service) stopTrack(v *movieSlot) {
	if v.voice != 0 {
		if a, ok := engine.ServiceOf[cinematic.Sound](s.world, cinematic.SoundID); ok {
			a.StopVideoSound(v.voice)
		}
		v.voice = 0
	}
}

func (s *Service) releaseMovie(v *movieSlot) {
	s.stopTrack(v)
	v.player.Close()
	*v = movieSlot{}
}

func (s *Service) closeMovies() {
	for i := range s.movies.slots {
		s.releaseMovie(&s.movies.slots[i])
	}
	s.movies.count = 0
}

func (s *Service) movieSlot(target videoTarget) *movieSlot {
	var free *movieSlot
	for i := range s.movies.slots {
		v := &s.movies.slots[i]
		if v.target == target {
			return v
		}
		if v.target.name == "" && free == nil {
			free = v
		}
	}
	return free
}

// PlayVideo owns one image element until stopped, replaced, or taken over by a sequence.
func (s *Service) PlayVideo(owner, root scene.NodeHandle, element string, id ids.AssetID) (int64, error) {
	if s == nil || s.sc == nil || !enabledRole(s.sc, owner) || !s.matches(root, "screen") || element == "" || len(element) > 256 || id.IsZero() {
		return 0, errors.New("video: expected a live owner, UI root, image name and clip")
	}
	target := videoTarget{root, element}
	v := s.movieSlot(target)
	if v == nil || v.run != 0 {
		return 0, errors.New("video: no available player for this surface")
	}
	next := movieSlot{movieRequest: movieRequest{target: target, asset: id, alpha: 1}, owner: owner, volume: 1}
	if err := s.openMovie(&next, s.localizedMedia(id)); err != nil {
		return 0, err
	}
	s.releaseMovie(v)
	s.movies.next++
	next.id = s.movies.next
	*v = next
	v.player.Play()
	return v.id, nil
}

func (s *Service) lookupMovie(owner scene.NodeHandle, id int64) *movieSlot {
	if s == nil || id <= 0 || s.sc == nil || !s.sc.IsAlive(owner) {
		return nil
	}
	for i := range s.movies.slots {
		v := &s.movies.slots[i]
		if v.owner == owner && v.id == id {
			return v
		}
	}
	return nil
}

// VideoState reports clip-relative nanoseconds and the latest audio drift in nanoseconds.
func (s *Service) VideoState(owner scene.NodeHandle, id int64) (matroska.Playback, int64, bool) {
	v := s.lookupMovie(owner, id)
	if v == nil {
		return matroska.Playback{}, 0, false
	}
	st := v.player.Status()
	if v.fault != nil {
		st.Phase = matroska.Failed
		st.Err = v.fault
	}
	return st, v.drift, true
}

func (s *Service) ControlVideo(owner scene.NodeHandle, id int64, action string, value int64) bool {
	v := s.lookupMovie(owner, id)
	if v == nil {
		return false
	}
	switch action {
	case "stop":
		s.stopTrack(v)
		v.player.Stop()
		v.position = 0
		v.fault = nil
	case "release":
		s.releaseMovie(v)
	case "retry":
		s.stopTrack(v)
		v.player.Close()
		v.position, v.fraction, v.drift = 0, 0, 0
		v.fault = s.openMovie(v, s.localizedMedia(v.asset))
		if v.fault != nil {
			return false
		}
		return v.player.Play()
	case "pause":
		s.stopTrack(v)
		return v.player.Pause()
	case "play":
		return v.player.Play()
	case "seek":
		if !v.player.SeekNS(value) {
			return false
		}
		v.position, v.fraction, v.drift = 0, 0, 0
		s.stopTrack(v)
	case "volume":
		if value < 0 || value > 100 {
			return false
		}
		v.volume = float32(value) / 100
	default:
		return false
	}
	return true
}

func (s *Service) VideoFrame(root scene.NodeHandle, name string) (*image.RGBA, float32) {
	if name != "" {
		if v := s.movieSlot(videoTarget{root, name}); v != nil && v.target.name != "" && v.fault == nil {
			if clip := v.player.Clip(); v.run != 0 && clip != nil && v.position >= clip.Out-clip.In {
				return nil, 0
			}
			return v.player.Picture().Pixels, v.alpha
		}
	}
	return nil, 0
}

func (s *Service) refreshMovies(c *engine.Context) {
	m := &s.movies
	for i := range m.slots {
		v := &m.slots[i]
		if v.target.name == "" {
			continue
		}
		if v.run == 0 {
			if !enabledRole(s.sc, v.owner) || !enabledRole(s.sc, v.target.root) {
				s.releaseMovie(v)
			}
			continue
		}
		found := false
		for _, r := range m.requests[:m.count] {
			if r.target == v.target && r.asset == v.asset && r.run == v.run && r.clip == v.clip {
				found = true
				break
			}
		}
		if !found {
			s.releaseMovie(v)
		}
	}
	for _, r := range m.requests[:m.count] {
		v := s.movieSlot(r.target)
		if v == nil {
			continue
		}
		if v.run == 0 {
			s.releaseMovie(v)
			v.volume = 1
			v.fault = s.openMovie(v, s.localizedMedia(r.asset))
		}
		v.movieRequest = r
	}
	for i := range m.slots {
		v := &m.slots[i]
		if v.target.name == "" || v.run == 0 && v.player.Status().Phase == matroska.Stopped {
			continue
		}
		if id := s.localizedMedia(v.asset); id != v.source {
			mode := v.player.Mode()
			// Keep the final picture until an explicit replay requests the new language.
			if v.run == 0 && mode == matroska.Ended {
				s.updateMovie(c, v)
				continue
			}
			if v.run == 0 && v.player.Clip() != nil {
				v.position = v.player.Status().Position
			}
			s.stopTrack(v)
			v.player.Close()
			v.fault = s.openMovie(v, id)
			if v.run == 0 {
				if mode == matroska.Paused {
					v.player.Pause()
				} else {
					v.player.Play()
				}
			}
		}
		s.updateMovie(c, v)
	}
}

func (s *Service) updateMovie(c *engine.Context, v *movieSlot) {
	if v.fault != nil {
		return
	}
	st := v.player.Poll()
	clip := v.player.Clip()
	if clip == nil {
		s.stopTrack(v)
		return
	}
	hold := c.Paused || c.Barrier || v.paused
	if v.run != 0 {
		if v.position >= st.Duration {
			s.stopTrack(v)
			v.player.Pause()
			return
		}
		if st.Phase == matroska.Ready || st.Phase == matroska.Paused {
			v.player.Play()
		}
		if v.position < st.Position || v.position-st.Position > matroska.Second/4 {
			s.stopTrack(v)
			v.player.SeekNS(v.position)
		} else if v.position > st.Position {
			v.player.Play()
			v.player.Advance(v.position - st.Position)
		}
	} else if v.position > 0 {
		v.player.SeekNS(min(st.Duration-1, v.position))
		v.position = 0
	} else if !hold && c.Dt > 0 && (st.Phase == matroska.Playing || st.Phase == matroska.Buffering) {
		d := v.fraction + c.Dt*matroska.Second
		n := math.Round(d)
		v.fraction = d - n
		v.player.Advance(int64(n))
		if v.player.Status().Position < st.Position {
			s.stopTrack(v)
		}
	}
	st = v.player.Status()
	if hold || v.mute || st.Phase != matroska.Playing && st.Phase != matroska.Buffering || st.Position >= st.Duration || clip.Samples() == 0 || s.world.Replaying() {
		s.stopTrack(v)
		return
	}
	s.syncTrack(v, clip, st.Position)
}

func (s *Service) syncTrack(v *movieSlot, clip *matroska.Clip, ns int64) {
	a, ok := engine.ServiceOf[cinematic.Sound](s.world, cinematic.SoundID)
	if !ok {
		return
	}
	gain := v.alpha * v.volume
	if v.voice != 0 {
		at, live := a.VideoSoundPosition(v.voice)
		v.drift = int64(math.Round(at*matroska.Second)) + v.anchor - ns
		if live && v.drift > -40_000_000 && v.drift < 40_000_000 {
			a.VideoSoundGain(v.voice, gain)
			return
		}
		s.stopTrack(v)
	}
	f := clip.Format()
	start, _ := media.Rescale(clip.In+ns, int64(f.Rate), matroska.Second)
	end, _ := media.Rescale(clip.Out, int64(f.Rate), matroska.Second)
	if start >= end {
		return
	}
	v.anchor = ns
	v.voice = a.PlayVideoSound(cinematic.AudioTrack{Reader: clip.Movie, Rate: f.Rate, Channels: f.Channels, Start: start, End: min(clip.Samples(), end), Gain: gain})
}

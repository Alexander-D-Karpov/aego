package audio

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/camera2d"
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/contracts/scriptwait"
	"go.akarpov.ru/aego/contracts/signals"
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/core/rng"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/recorder"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/vm"
)

const (
	ServiceID     = ID + ".voices"
	SystemReady   = ID + ".ready"
	SystemWorld   = ID + ".world"
	ScriptModule  = "aego/audio"
	KindSound     = ScriptModule + ".Sound"
	sigCompleted  = 0
	OwnerFade     = 0.05
	stealFade     = 0.02
	musicPriority = 100
	epsilon       = 1e-3
	rngSeed       = 0x5eeda0d1
	recPlay       = "audio.play"
	recStop       = "audio.stop"
)

var typeSound = abi.HandleID(KindSound)

type Sound uint64

func soundOf(k uint64) Sound {
	return Sound(k)
}

func (s Sound) key() uint64 {
	return uint64(s)
}

func (s Sound) voice() mix.VoiceID {
	return mix.VoiceID{Index: uint32(s), Gen: uint32(s >> 32)}
}

func soundFor(id mix.VoiceID) Sound {
	return Sound(uint64(id.Gen)<<32 | uint64(id.Index))
}

type Options struct {
	Volume   float32
	Pitch    float32
	Pan      float32
	Bus      Bus
	Loop     bool
	FadeIn   float32
	Priority int64
	Unscaled bool
}

type voiceRec struct {
	origin      float64
	personal    int
	clip        ids.AssetID
	id          mix.VoiceID
	owner       scene.NodeHandle
	event       ids.AssetID
	sp          Spatial
	at          mathx.Vec2
	volume      float32
	clipGain    float32
	sentG       float32
	sentP       float32
	pitch       float32
	bus         Bus
	loop        bool
	born        uint64
	cancel      chan struct{}
	source      bool
	spatial     bool
	follow      bool
	game        bool
	held        bool
	user        bool
	stopped     bool
	stopPending bool
	stopFade    float32
	music       bool
	length      float32
}

type zoneState struct {
	weight    float32
	winner    bool
	competing int
	node      scene.NodeHandle
	inside    bool
	seen      bool
	seq       uint64
}

type coolEntry struct {
	id    ids.AssetID
	until float64
}

type playReq struct {
	cinematic   bool
	resumeLoop  bool
	loopSeconds float64
	offset      media.Tick
	resolved    bool
	personal    int
	clip        ids.AssetID
	event       ids.AssetID
	owner       scene.NodeHandle
	sp          Spatial
	at          mathx.Vec2
	volume      float32
	pitch       float32
	pan         float32
	fade        float32
	bus         int
	prio        int32
	source      bool
	spatial     bool
	follow      bool
	loop        bool
	game        bool
	music       bool
}

type Service struct {
	local          listeners
	m              *Module
	scene          *scene.Scene
	world          *engine.World
	hub            signals.Hub
	rng            *rng.Source
	recs           []voiceRec
	zones          []zoneState
	cool           []coolEntry
	pending        []scene.NodeHandle
	worldG         [busCount]float32
	fades          [busCount]float32
	exits          [busCount]float32
	roomTargets    [mix.MaxSends]float32
	roomActive     uint64
	score          *scorePlayer
	music          mix.VoiceID
	musicClip      ids.AssetID
	inheritedMusic bool
	heldLoop       persistence.LoopPosition
	listen         mathx.Vec2
	// listenerNode is zero when the last update used the camera or default-position fallback.
	listenerNode scene.NodeHandle
	time         float64
	seq          uint64
	born         uint64
	ready        bool
	paused       bool
	all          bool
	lib          *data.Library
}

func NewService(m *Module, s *scene.Scene, w *engine.World) *Service {
	svc := &Service{m: m, scene: s, world: w, rng: rng.New(rngSeed)}
	for b := range svc.worldG {
		svc.worldG[b] = 1
	}
	if w != nil {
		svc.hub, _ = engine.ServiceOf[signals.Hub](w, signals.ServiceID)
	}
	return svc
}

func Of(w *engine.World) *Service {
	if w == nil {
		return nil
	}
	s, _ := engine.ServiceOf[*Service](w, ServiceID)
	return s
}

func (s *Service) mixer() *mix.Mixer {
	if s.m == nil {
		return nil
	}
	return s.m.mixer
}

func (s *Service) replaying() bool {
	return s.world.Replaying()
}

func (s *Service) find(id mix.VoiceID) int {
	if !id.Valid() {
		return -1
	}
	for i := range s.recs {
		if s.recs[i].id == id {
			return i
		}
	}
	return -1
}

func (s *Service) alive(key uint64) bool {
	return s.find(Sound(key).voice()) >= 0
}

func translation(m mathx.Mat3) mathx.Vec2 {
	return mathx.Vec2{X: m[6], Y: m[7]}
}

func (s *Service) posOf(owner scene.NodeHandle, at mathx.Vec2, follow bool) mathx.Vec2 {
	if follow && !owner.IsZero() && s.scene.IsAlive(owner) {
		return translation(s.scene.RenderWorld(owner))
	}
	return at
}

type VoiceInfo struct {
	Clip                 ids.AssetID
	Pan, Pitch           float32
	Bus                  Bus
	Loop, PausedWithGame bool
	Position             mathx.Vec2
	Gain                 float32
	Spatial              bool
	Source               bool
	Owner                scene.NodeHandle
}

func (s *Service) Scene() *scene.Scene {
	return s.scene
}

func (s *Service) Listener() mathx.Vec2 {
	return s.listen
}

// ListenerNode returns the actual selected listener, not an inferred position.
func (s *Service) ListenerNode() scene.NodeHandle {
	return s.listenerNode
}

// WorldBusGain returns the last zone-selected world-layer target.
func (s *Service) WorldBusGain(bus Bus) float32 {
	if s == nil || int(bus) >= len(s.worldG) {
		return 1
	}
	return s.worldG[bus]
}

func (s *Service) EachVoice(fn func(VoiceInfo)) {
	for i := range s.recs {
		r := &s.recs[i]
		if r.stopped {
			continue
		}
		fn(VoiceInfo{Clip: r.clip, Position: s.posOf(r.owner, r.at, r.follow), Gain: r.sentG, Pan: r.sentP, Pitch: r.pitch, Bus: r.bus, Loop: r.loop, PausedWithGame: r.game, Spatial: r.spatial, Source: r.source, Owner: r.owner})
	}
}

func (s *Service) SourceLength(h scene.NodeHandle) float32 {
	for i := range s.recs {
		if r := &s.recs[i]; r.source && r.owner == h && !r.stopped {
			return r.length
		}
	}
	return 0
}

func (s *Service) resolver() asset.Resolver {
	if s.scene == nil {
		return nil
	}
	return s.scene.Resolver()
}

func (s *Service) record(name string, owner scene.NodeHandle) {
	if s.world == nil || s.world.Recorder == nil {
		return
	}
	var id ids.NodeID
	if !owner.IsZero() && s.scene != nil && s.scene.IsAlive(owner) {
		id = s.scene.ID(owner)
	}
	s.world.Recorder.Add(recorder.Audio, id, ids.NodeID{}, name, "")
}

func (s *Service) start(r *playReq) Sound {
	mx := s.mixer()
	if mx == nil || r.clip.IsZero() {
		return 0
	}
	if !r.resumeLoop {
		s.record(recPlay, r.owner)
	}
	if s.replaying() {
		return 0
	}
	// A voice keeps the decoder or PCM selected at start through completion.
	if !r.resolved && s.world != nil {
		if media, ok := engine.ServiceOf[localization.Media](s.world, localization.ServiceID); ok {
			resolved := *r
			resolved.clip = media.Media(r.clip)
			if resolved.clip.IsZero() {
				return 0
			}
			r = &resolved
		}
	}
	c, err := s.m.clip(s.resolver(), r.clip)
	if err != nil {
		s.m.warnAsset(r.clip, err)
		return 0
	}
	bus := r.bus
	if bus < 0 || bus >= mx.BusCount() {
		bus = c.Bus
		if c.Art != nil && c.Art.Bus != "" {
			if idx, ok := mx.Bus(c.Art.Bus); ok {
				bus = idx
			}
		}
	}
	vol := r.volume * c.Gain
	gain, pan := vol, r.pan
	if r.personal > 0 {
		gain *= s.cueGain(r.personal - 1)
	}
	if r.spatial {
		s.prepareListeners()
		g, p := s.spatialAt(r.sp, s.posOf(r.owner, r.at, r.follow))
		gain, pan = vol*g, p
	}
	p := mix.PlayParams{Bus: bus, Gain: gain, Pan: pan, Pitch: r.pitch, Priority: r.prio, Loop: r.loop, FadeIn: r.fade}
	var cancel chan struct{}
	var start int64
	var origin float64
	if r.resumeLoop {
		start = loopFrame(c, r.loopSeconds)
	}
	if r.cinematic {
		rate, frames := c.Art.Rate, c.Art.Frames
		if c.Mem != nil {
			rate, frames = c.Mem.Rate, c.Mem.Frames()
		}
		start, err = media.Rescale(int64(r.offset), int64(rate), int64(media.Second))
		if err != nil || start < 0 || start >= frames {
			return 0
		}
	}
	if c.Mem != nil {
		p.Memory = c.Mem
		if r.cinematic && p.Memory.Loop {
			single := *p.Memory
			single.Loop = false
			p.Memory = &single
		}
	} else {
		if r.cinematic || r.resumeLoop {
			origin = float64(start) / float64(c.Art.Rate)
		}
		st, cn, err := c.streamAt(r.loop, start)
		if err != nil {
			s.m.warnAsset(r.clip, err)
			return 0
		}
		p.Stream, cancel = st, cn
	}
	var id mix.VoiceID
	if r.cinematic || r.resumeLoop {
		var out [1]mix.VoiceID
		if p.Memory == nil {
			start = 0
		}
		if mx.Schedule([]mix.Cue{{PlayParams: p, Seek: start}}, nil, out[:]) {
			id = out[0]
		}
	} else {
		id = mx.Play(p)
	}
	if !id.Valid() {
		if cancel != nil {
			close(cancel)
		}
		return 0
	}
	s.born++
	rec := voiceRec{
		clip: r.clip, personal: r.personal, origin: origin,
		id: id, owner: r.owner, event: r.event, sp: r.sp, at: r.at, volume: vol, clipGain: c.Gain,
		sentG: gain, sentP: pan, pitch: r.pitch, bus: Bus(bus), loop: r.loop, born: s.born, cancel: cancel, source: r.source, spatial: r.spatial,
		follow: r.follow, game: r.game, music: r.music, length: c.Seconds,
	}
	if s.wantPause(&rec) {
		rec.held = true
		mx.Pause(id)
	}
	s.recs = append(s.recs, rec)
	return soundFor(id)
}

func (s *Service) request(clip ids.AssetID, o Options, owner scene.NodeHandle) playReq {
	vol, pitch := o.Volume, o.Pitch
	if vol == 0 {
		vol = 1
	}
	if pitch == 0 {
		pitch = 1
	}
	bus := int(o.Bus)
	if o.Bus == BusMaster {
		bus = -1
	}
	return playReq{
		clip: clip, owner: owner, volume: vol, pitch: pitch, pan: o.Pan, bus: bus, loop: o.Loop,
		fade: o.FadeIn, prio: int32(min(max(o.Priority, 0), 255)), game: !o.Unscaled,
	}
}

func (s *Service) Play(clip ids.AssetID, o Options, owner scene.NodeHandle) Sound {
	r := s.request(clip, o, owner)
	return s.start(&r)
}

func (s *Service) PlayAt(clip ids.AssetID, pos mathx.Vec2, o Options, owner scene.NodeHandle) Sound {
	r := s.request(clip, o, owner)
	r.spatial, r.at, r.sp = true, pos, defaultSpatial
	return s.start(&r)
}

func (s *Service) PlayEvent(ev ids.AssetID, owner scene.NodeHandle) Sound {
	return s.playEvent(ev, owner, mathx.Vec2{}, false, false)
}

func (s *Service) PlayEventAt(ev ids.AssetID, pos mathx.Vec2, owner scene.NodeHandle) Sound {
	return s.playEvent(ev, owner, pos, true, false)
}

func (s *Service) library() (*data.Library, error) {
	if s.lib == nil {
		src, ok := s.scene.Resolver().(asset.DataSource)
		if !ok {
			return nil, data.ErrNoSource
		}
		s.lib = data.NewLibrary(s.scene.Registry(), src)
	}
	return s.lib, nil
}

func (s *Service) event(id ids.AssetID) (*Event, error) {
	l, err := s.library()
	if err != nil {
		return nil, err
	}
	return data.Get[Event](l, id)
}

func (s *Service) playEvent(id ids.AssetID, owner scene.NodeHandle, at mathx.Vec2, positioned, source bool) Sound {
	ev, err := s.event(id)
	if err != nil {
		s.m.warnAsset(id, err)
		return 0
	}
	return s.playResolved(id, ev, owner, at, positioned, source)
}

func (s *Service) Trigger(key ids.AssetID, ev *Event, owner scene.NodeHandle) Sound {
	if ev == nil {
		return 0
	}
	return s.playResolved(key, ev, owner, mathx.Vec2{}, false, false)
}

func (s *Service) TriggerAt(key ids.AssetID, ev *Event, pos mathx.Vec2, owner scene.NodeHandle) Sound {
	if ev == nil {
		return 0
	}
	return s.playResolved(key, ev, owner, pos, true, false)
}

func (s *Service) outputBus(assetID ids.AssetID, id string, fallback Bus) (int, bool) {
	if id == "" {
		return int(fallback), true
	}
	mx := s.mixer()
	if mx == nil {
		return 0, false
	}
	i, ok := mx.Bus(id)
	if !ok {
		s.m.warnAsset(assetID, fmt.Errorf("audio: missing output bus %q", id))
	}
	return i, ok
}

func (s *Service) playResolved(id ids.AssetID, ev *Event, owner scene.NodeHandle, at mathx.Vec2, positioned, source bool) Sound {
	bus, ok := s.outputBus(id, ev.Output, ev.Bus)
	if !ok {
		return 0
	}
	if source {
		s.StopSource(owner, stealFade)
	}
	if !s.allow(id, ev) {
		return 0
	}
	clip, ok := s.variant(ev)
	if !ok {
		return 0
	}
	vol := ev.Volume * (1 - ev.VolumeRand*s.rng.Float32())
	pitch := ev.Pitch * (1 + ev.PitchRand*(2*s.rng.Float32()-1))
	r := playReq{
		clip: clip, event: id, owner: owner, at: at, volume: vol, pitch: pitch, bus: bus, loop: ev.Loop,
		prio: ev.Priority, source: source, game: ev.PauseWith == PauseGame, spatial: ev.Spatial, follow: !positioned,
		sp: Spatial{Min: ev.MinDistance, Max: ev.MaxDistance, Width: ev.PanWidth, Rolloff: ev.Rolloff},
	}
	return s.start(&r)
}

func (s *Service) variant(ev *Event) (ids.AssetID, bool) {
	n := 0
	for _, v := range ev.Variants {
		if !v.IsZero() {
			n++
		}
	}
	if n == 0 {
		return ids.AssetID{}, false
	}
	k := min(int(s.rng.Float32()*float32(n)), n-1)
	for _, v := range ev.Variants {
		if v.IsZero() {
			continue
		}
		if k == 0 {
			return v.ID, true
		}
		k--
	}
	return ids.AssetID{}, false
}

func (s *Service) coolIndex(id ids.AssetID) int {
	for i := range s.cool {
		if s.cool[i].id == id {
			return i
		}
	}
	return -1
}

func (s *Service) allow(id ids.AssetID, ev *Event) bool {
	if ev.Cooldown > 0 {
		until := s.time + float64(ev.Cooldown)
		switch i := s.coolIndex(id); {
		case i >= 0 && s.time < s.cool[i].until:
			return false
		case i >= 0:
			s.cool[i].until = until
		default:
			s.cool = append(s.cool, coolEntry{id: id, until: until})
		}
	}
	if ev.MaxVoices <= 0 {
		return true
	}
	for {
		n, victim := 0, -1
		mx := s.mixer()
		for i := range s.recs {
			r := &s.recs[i]
			if r.event != id || r.stopped {
				continue
			}
			n++
			switch {
			case victim < 0:
				victim = i
			case ev.Steal == StealQuietest && mx != nil && mx.VoiceGain(r.id) < mx.VoiceGain(s.recs[victim].id):
				victim = i
			case ev.Steal != StealQuietest && r.born < s.recs[victim].born:
				victim = i
			}
		}
		if n < int(ev.MaxVoices) {
			return true
		}
		if ev.Steal == StealNone || victim < 0 {
			return false
		}
		s.stopRec(victim, stealFade)
	}
}

func (s *Service) CurrentMusic() Sound {
	return soundFor(s.music)
}

// HoldPortalMusic keeps the mixer voice and stream feeder alive while the scene detaches.
func (s *Service) HoldPortalMusic() func(*engine.World) {
	if s.score != nil {
		return s.holdScore()
	}
	i := s.find(s.music)
	if i < 0 || s.recs[i].stopped {
		return nil
	}
	rec, clip := s.recs[i], s.musicClip
	s.heldLoop = s.LoopPosition()
	s.recs = slices.Delete(s.recs, i, i+1)
	s.music = mix.VoiceID{}
	return func(w *engine.World) {
		if !rec.id.Valid() {
			return
		}
		defer func() { rec.id = mix.VoiceID{}; s.heldLoop = persistence.LoopPosition{} }()
		dst := Of(w)
		if dst == nil || dst.m != s.m || dst.music.Valid() {
			if mx := s.mixer(); mx != nil {
				s.m.releaseVoice(rec.id, OwnerFade, false)
			}
			s.finish(&rec, false)
			return
		}
		dst.born++
		rec.born = dst.born
		dst.recs = append(dst.recs, rec)
		dst.music, dst.musicClip = rec.id, clip
		dst.inheritedMusic = dst != s
	}
}

func (s *Service) Music(clip ids.AssetID, fade float32) Sound {
	if s.score == nil && s.inheritedMusic {
		s.inheritedMusic = false
		if i := s.find(s.music); i >= 0 && !s.recs[i].stopped && s.musicClip == clip {
			return s.CurrentMusic()
		}
	}
	s.StopMusic(fade)
	r := playReq{clip: clip, volume: 1, pitch: 1, bus: int(BusMusic), loop: true, fade: fade, prio: musicPriority, music: true}
	snd := s.start(&r)
	s.music = snd.voice()
	s.musicClip = clip
	return snd
}

func (s *Service) StopMusic(fade float32) {
	if s.score != nil {
		s.score.release()
		s.score = nil
		for i := range s.recs {
			if s.recs[i].music {
				s.stopRec(i, fade)
			}
		}
	}
	if i := s.find(s.music); i >= 0 {
		s.stopRec(i, fade)
	}
	s.music = mix.VoiceID{}
}

func (s *Service) stopRec(i int, fade float32) {
	r := &s.recs[i]
	if r.stopped {
		return
	}
	r.stopped = true
	s.record(recStop, r.owner)
	if mx := s.mixer(); mx != nil {
		r.stopPending = !mx.Stop(r.id, fade)
		r.stopFade = fade
	}
}

func (s *Service) Stop(h Sound, fade float32) {
	if i := s.find(h.voice()); i >= 0 {
		s.stopRec(i, fade)
	}
}

func (s *Service) Pause(h Sound, on bool) {
	if i := s.find(h.voice()); i >= 0 {
		s.recs[i].user = on
		s.syncPause(&s.recs[i])
	}
}

func (s *Service) SetVolume(h Sound, v float32) {
	i := s.find(h.voice())
	if i < 0 {
		return
	}
	r := &s.recs[i]
	r.volume = max(v, 0) * r.clipGain
	if mx := s.mixer(); mx != nil && !r.spatial && !r.stopped {
		mx.SetGain(r.id, r.volume, 0)
		r.sentG = r.volume
	}
}

func (s *Service) SetPitch(h Sound, p float32) {
	if i := s.find(h.voice()); i >= 0 {
		if mx := s.mixer(); mx != nil {
			if mx.SetPitch(s.recs[i].id, p) {
				s.recs[i].pitch = p
			}
		}
	}
}

func (s *Service) SetPan(h Sound, p float32) {
	i := s.find(h.voice())
	if i < 0 || s.recs[i].spatial {
		return
	}
	if mx := s.mixer(); mx != nil {
		mx.SetPan(s.recs[i].id, p)
		s.recs[i].sentP = p
	}
}

func (s *Service) Done(h Sound) bool {
	return s.find(h.voice()) < 0
}

func (s *Service) Playing(h Sound) bool {
	i := s.find(h.voice())
	return i >= 0 && !s.recs[i].stopped && !s.recs[i].held
}

func (s *Service) Position(h Sound) float32 {
	i := s.find(h.voice())
	if mx := s.mixer(); mx != nil && i >= 0 {
		pos := mx.Position(h.voice())
		if r := s.recs[i]; r.music && r.cancel != nil {
			pos += float32(r.origin)
		}
		return pos
	}
	return 0
}

func (s *Service) PauseAll(on bool) {
	s.all = on
	for i := range s.recs {
		s.syncPause(&s.recs[i])
	}
}

func (s *Service) Voices() int {
	return len(s.recs)
}

func (s *Service) PlaySource(h scene.NodeHandle) Sound {
	c, ok := scene.Get[AudioSource2D](s.scene, h)
	if !ok {
		return 0
	}
	var snd Sound
	if !c.Event.IsZero() {
		snd = s.playEvent(c.Event.ID, h, mathx.Vec2{}, false, true)
	} else {
		bus, ok := s.outputBus(c.Clip.ID, c.Output, c.Bus)
		if !ok {
			return 0
		}
		s.StopSource(h, stealFade)
		r := playReq{
			clip: c.Clip.ID, owner: h, source: true, volume: c.Volume, pitch: c.Pitch, pan: c.Pan, bus: bus,
			loop: c.Loop, game: c.PauseWith == PauseGame, spatial: c.Spatial, follow: true,
			sp: Spatial{Min: c.MinDistance, Max: c.MaxDistance, Width: c.PanWidth, Rolloff: c.Rolloff},
		}
		snd = s.start(&r)
	}
	if snd == 0 {
		return 0
	}
	c.Playing, c.Position = true, 0
	s.m.started.Emit(s.world, h)
	return snd
}

func (s *Service) StopSource(h scene.NodeHandle, fade float32) {
	for i := range s.recs {
		if r := &s.recs[i]; r.source && r.owner == h {
			s.stopRec(i, fade)
		}
	}
}

func (s *Service) SourcePlaying(h scene.NodeHandle) bool {
	for i := range s.recs {
		if r := &s.recs[i]; r.source && r.owner == h && !r.stopped {
			return true
		}
	}
	return false
}

func (s *Service) wantPause(r *voiceRec) bool {
	return r.user || s.all || (r.game && s.paused)
}

func (s *Service) syncPause(r *voiceRec) {
	want := s.wantPause(r)
	if want == r.held || r.stopped {
		return
	}
	r.held = want
	if mx := s.mixer(); mx != nil {
		if want {
			mx.Pause(r.id)
		} else {
			mx.Resume(r.id)
		}
	}
}

func (s *Service) startOnPlay() {
	s.pending = s.pending[:0]
	scene.Query1[AudioSource2D](s.scene).Each(func(h scene.NodeHandle, c *AudioSource2D) {
		if c.PlayOnStart && s.scene.EffectiveEnabled(h) {
			s.pending = append(s.pending, h)
		}
	})
	for _, h := range s.pending {
		s.PlaySource(h)
	}
}

func (s *Service) listener() mathx.Vec2 {
	s.listenerNode = scene.NodeHandle{}
	found := false
	var pos mathx.Vec2
	scene.Query1[AudioListener2D](s.scene).Each(func(h scene.NodeHandle, l *AudioListener2D) {
		if found || !l.Active || !s.scene.EffectiveEnabled(h) {
			return
		}
		found, pos = true, translation(s.scene.RenderWorld(h))
		s.listenerNode = h
	})
	if found {
		return pos
	}
	if v, ok := engine.ServiceOf[camera2d.Viewer](s.world, camera2d.ServiceID); ok {
		if p, ok := v.ViewCenter(); ok {
			return p
		}
	}
	return mathx.Vec2{}
}

func (s *Service) zoneFor(h scene.NodeHandle) *zoneState {
	for i := range s.zones {
		if s.zones[i].node == h {
			return &s.zones[i]
		}
	}
	s.zones = append(s.zones, zoneState{node: h})
	return &s.zones[len(s.zones)-1]
}

func (s *Service) updateZones() {
	for i := range s.zones {
		s.zones[i].seen = false
	}
	scene.Query1[AudioZone2D](s.scene).Each(func(h scene.NodeHandle, z *AudioZone2D) {
		st := s.zoneFor(h)
		st.winner, st.competing = false, 0
		st.weight = s.zoneWeight(h, z)
		in := st.weight > 0
		st.seen = true
		if in && !st.inside {
			s.seq++
			st.seq = s.seq
		}
		st.inside = in
	})
	n := 0
	for _, z := range s.zones {
		if z.seen {
			s.zones[n] = z
			n++
		}
	}
	s.zones = s.zones[:n]
	s.applyZones()
}

func (s *Service) applyZones() {
	mx := s.mixer()
	for b := 0; b < busCount; b++ {
		target := float32(1)
		var best *AudioZone2D
		var bestSeq uint64
		var winner *zoneState
		var competing int
		for i := range s.zones {
			z := &s.zones[i]
			if !z.inside {
				continue
			}
			c, ok := scene.Get[AudioZone2D](s.scene, z.node)
			if !ok || int(c.Bus) != b {
				continue
			}
			competing++
			if best == nil || c.Priority > best.Priority || (c.Priority == best.Priority && z.seq > bestSeq) {
				best, bestSeq, winner = c, z.seq, z
			}
		}
		s.fades[b] = s.exits[b]
		if best != nil {
			winner.winner, winner.competing = true, competing
			target = 1 + (best.Gain-1)*winner.weight
			if winner.weight == 1 {
				target = best.Gain
			}
			s.fades[b], s.exits[b] = zoneTime(best.EnterTime, best.FadeTime), zoneTime(best.ExitTime, best.FadeTime)
		}
		if mx != nil && !s.replaying() {
			s.applyRoom(b, best, winner)
		}
		if target == s.worldG[b] || mx == nil || s.replaying() {
			continue
		}
		if mx.SetBusLayer(b, mix.LayerWorld, target, s.fades[b]) {
			s.m.resetWorld &^= 1 << b
			s.worldG[b] = target
		}
	}
}

func (s *Service) update(ctx *engine.Context) {
	s.updateScore()
	s.pruneMix(false)
	if t := ctx.Time; t != nil {
		s.time += t.Span(clock.Game).Delta
		s.paused = t.Paused()
	}
	if !s.prepareListeners() {
		s.listen = s.listener()
	}
	s.updateZones()
	mx := s.mixer()
	if mx == nil {
		return
	}
	for i := 0; i < len(s.recs); i++ {
		r := &s.recs[i]
		if r.stopped {
			if r.stopPending {
				r.stopPending = !mx.Stop(r.id, r.stopFade)
			}
			continue
		}
		if !r.owner.IsZero() && !s.scene.IsAlive(r.owner) {
			s.stopRec(i, OwnerFade)
			continue
		}
		s.syncPause(r)
		if r.personal > 0 {
			g := r.volume * s.cueGain(r.personal-1)
			if mathx.Abs(g-r.sentG) > epsilon && mx.SetGain(r.id, g, 0.01) {
				r.sentG = g
			}
		} else if r.spatial {
			g, p := s.spatialAt(r.sp, s.posOf(r.owner, r.at, r.follow))
			g *= r.volume
			if s.local.enabled {
				a := min(1, max(0, ctx.Unscaled)/.05)
				g = r.sentG + (g-r.sentG)*float32(a)
				p = r.sentP + (p-r.sentP)*float32(a)
			}
			if mathx.Abs(g-r.sentG) > epsilon && mx.SetGain(r.id, g, 0) {
				r.sentG = g
			}
			if mathx.Abs(p-r.sentP) > epsilon && mx.SetPan(r.id, p) {
				r.sentP = p
			}
		}
		if r.source {
			if c, ok := scene.Get[AudioSource2D](s.scene, r.owner); ok {
				c.Playing, c.Position = true, mx.Position(r.id)
			}
		}
	}
}

func (s *Service) complete(key uint64, finished bool) {
	src := signals.Source{Kind: signals.KindHandle, A: key, B: typeSound}
	if s.hub != nil {
		if s.hub.Wants(src) {
			args := s.hub.Args(1)
			args[0] = vm.Bool(finished)
			s.hub.Emit(src, sigCompleted, args)
		}
		s.hub.End(src)
	}
	if w, ok := engine.ServiceOf[scriptwait.Waker](s.world, scriptwait.ServiceID); ok {
		w.Complete(typeSound, key)
	}
}

func (s *Service) finish(r *voiceRec, finished bool) {
	if r.cancel != nil {
		close(r.cancel)
		r.cancel = nil
	}
	if r.music && s.music == r.id {
		s.music = mix.VoiceID{}
	}
	if r.source && s.scene.IsAlive(r.owner) {
		if !s.SourcePlaying(r.owner) {
			if c, ok := scene.Get[AudioSource2D](s.scene, r.owner); ok {
				c.Playing = false
				if finished {
					c.Position = r.length
				}
			}
		}
		s.m.finished.Emit(s.world, r.owner, finished)
	}
	s.complete(soundFor(r.id).key(), finished)
}

func (s *Service) onEvent(ev mix.Event) bool {
	i := s.find(ev.Voice)
	if i < 0 {
		return false
	}
	if ev.Kind == mix.EvStarved {
		return true
	}
	r := s.recs[i]
	s.recs = slices.Delete(s.recs, i, i+1)
	s.finish(&r, ev.Kind == mix.EvFinished && !r.stopped)
	return true
}

func (s *Service) drop(kill bool, fade float32) {
	if s.score != nil {
		s.score.release()
		s.score = nil
	}
	mx := s.mixer()
	recs := s.recs
	s.recs = nil
	for i := range recs {
		r := &recs[i]
		if mx != nil && (kill || !r.stopped || r.stopPending) {
			s.m.releaseVoice(r.id, fade, kill)
		}
		s.finish(r, false)
	}
	s.music = mix.VoiceID{}
}

func (s *Service) close() {
	s.pruneMix(true)
	s.restoreRooms()
	s.drop(false, OwnerFade)
	if mx := s.mixer(); mx != nil {
		for b := range s.worldG {
			if s.worldG[b] != 1 {
				pendingBus(&s.m.resetWorld, b, mx.SetBusLayer(b, mix.LayerWorld, 1, OwnerFade))
				s.worldG[b] = 1
			}
		}
	}
}

type readySystem struct{}

func (readySystem) Run(ctx *engine.Context) {
	if s := Of(ctx.World); s != nil && !s.ready {
		s.ready = true
		s.startOnPlay()
	}
}

type worldSystem struct{}

func (worldSystem) Run(ctx *engine.Context) {
	if s := Of(ctx.World); s != nil {
		s.update(ctx)
	}
}

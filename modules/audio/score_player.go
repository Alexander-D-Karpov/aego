package audio

import (
	"errors"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/scene"
)

var errScoreBudget = errors.New("audio: no room for the whole music transition")
var errScoreLocked = errors.New("audio: a higher priority transition is pending")

type scorePlayer struct {
	layer          SnapshotHandle
	resumeID       ids.AssetID
	resumeNext     string
	resumePriority int
	id             ids.AssetID
	score          *MusicScore
	current        *scorePart
	pending        *scorePlan
	message        string
	failedMusic    ids.AssetID
}

type scorePart struct {
	section       MusicSection
	loop          sectionLoop
	start, offset uint64
	voices        []mix.VoiceID
	stems         []MusicStem
	ids           []mix.VoiceID
}

type scorePlan struct {
	id           ids.AssetID
	score        *MusicScore
	part         scorePart
	rule         MusicTransition
	at, deadline uint64
	priority     int
	submitted    bool
	cues         []mix.Cue
	records      []voiceRec
}

func (p *scorePlan) release() {
	if p == nil || p.submitted {
		return
	}
	for i := range p.records {
		if ch := p.records[i].cancel; ch != nil {
			close(ch)
			p.records[i].cancel = nil
		}
	}
}
func (p *scorePlayer) release() {
	p.pending.release()
	p.layer.Release()
}

func (p *scorePlayer) switchMix(m *Module, next SectionMix) {
	if p.current != nil && p.current.section.Snapshot == next && p.layer.Active() {
		return
	}
	p.layer.Release()
	p.layer = SnapshotHandle{}
	if next == MixInherit {
		return
	}
	preset, _ := SnapshotPreset(sectionMixes[next])
	handle, err := m.applyMix(nil, scene.NodeHandle{}, preset, 0, 1)
	if err != nil {
		p.message = err.Error()
		return
	}
	p.layer = handle
}

func scaleFrames(n uint64, from, to int) uint64 {
	return (n*uint64(to) + uint64(from)/2) / uint64(from)
}

func (p *scorePart) phase(now uint64) uint64 {
	if now < p.start {
		return p.offset
	}
	return now - p.start + p.offset
}

func (p *scorePart) boundary(score *MusicScore, when string, now uint64, rate int) uint64 {
	if when == "now" {
		return now
	}
	now = max(now, p.start)
	pos := p.phase(now)
	var next uint64
	switch when {
	case "beat", "bar":
		first := scaleFrames(uint64(p.section.First), p.loop.rate, rate)
		next, _ = p.section.grid(rate, first).Next(pos, when == "bar")
	default:
		frame := p.loop.end
		for _, m := range score.Markers {
			if m.Section == p.section.ID && m.Name == when {
				frame = m.Frame
				break
			}
		}
		next = scaleFrames(uint64(frame), p.loop.rate, rate)
		if next < pos {
			period := scaleFrames(uint64(p.loop.end-p.loop.start), p.loop.rate, rate)
			if period == 0 {
				return now
			}
			next += ((pos - next + period - 1) / period) * period
		}
	}
	return now + (next - pos)
}

// PlayScore accepts the request after validation. Buffered streams become audible as one group.
func (s *Service) PlayScore(id ids.AssetID, section string, priority int) error {
	s.updateScore()
	if p := s.score; p != nil {
		if n := p.pending; n != nil {
			if n.id == id && (n.rule.To == section || section == "" && n.rule.To == n.score.Entry) {
				n.priority = max(n.priority, priority)
				return nil
			}
			if n.priority > priority {
				return errScoreLocked
			}
		}
		if p.id == id {
			return s.changeSection(section, priority)
		}
	}
	l, err := s.library()
	if err != nil {
		return err
	}
	score, err := data.Get[MusicScore](l, id)
	if err != nil {
		return err
	}
	return s.beginScore(id, score, section, priority, nil)
}

func (s *Service) beginScore(id ids.AssetID, score *MusicScore, section string, priority int, saved *musicState) error {
	mx := s.mixer()
	if mx == nil {
		return errNoOutput
	}
	src, _ := s.resolver().(asset.AudioSource)
	if err := score.Check(func(id ids.AssetID) (*asset.AudioArtifact, error) {
		b, ok := asset.BuiltinAudio(id)
		if !ok && src != nil {
			b, ok = src.Audio(id)
		}
		if !ok {
			return nil, errNoClip
		}
		return asset.DecodeAudio(b)
	}, func(name string) bool { _, ok := mx.Bus(name); return ok }); err != nil {
		return err
	}
	if section == "" {
		section = score.Entry
	}
	p := &scorePlayer{id: id, score: score}
	if err := p.prepare(s, MusicTransition{To: section, Boundary: "now", Curve: "cut"}, priority, saved); err != nil {
		return err
	}
	n := p.pending
	if old := s.score; old != nil {
		cancelPriority := priority
		if saved != nil && old.pending != nil {
			cancelPriority = old.pending.priority
		}
		if err := s.CancelSection(cancelPriority); err != nil {
			n.release()
			return err
		}
		if old.current != nil {
			// Keep the current score and mix until all replacement streams have buffered.
			old.pending = n
			old.failedMusic = ids.AssetID{}
			old.message, old.resumeNext = "", ""
			p = old
		} else {
			old.release()
		}
	}
	s.score = p
	s.updateScore()
	if p.pending == nil && p.current != &n.part {
		if p.current == nil {
			s.score = nil
		}
		return errScoreBudget
	}
	return nil
}

func (s *Service) changeSection(target string, priority int) error {
	s.updateScore()
	p := s.score
	if p == nil {
		return errors.New("audio: start a score before changing section")
	}
	if target == "" {
		target = p.score.Entry
	}
	if n := p.pending; n != nil {
		if n.id == p.id && n.rule.To == target {
			n.priority = max(n.priority, priority)
			return nil
		}
		if n.priority > priority {
			return errScoreLocked
		}
	}
	if p.current != nil && p.current.section.ID == target {
		return s.CancelSection(priority)
	}
	var rule MusicTransition
	if p.current == nil {
		rule = MusicTransition{To: target, Boundary: "now", Curve: "cut"}
	} else {
		for _, r := range p.score.Transitions {
			if r.From == p.current.section.ID && r.To == target {
				rule = r
				break
			}
		}
		if rule.To == "" {
			return fmt.Errorf("audio: no transition from %q to %q", p.current.section.ID, target)
		}
	}
	if err := p.prepare(s, rule, priority, nil); err != nil {
		return err
	}
	s.updateScore()
	if p.pending == nil && (p.current == nil || p.current.section.ID != target) {
		return errScoreBudget
	}
	return nil
}

func (s *Service) CancelSection(priority int) error {
	p := s.score
	if p == nil || p.pending == nil {
		return nil
	}
	n := p.pending
	if n.priority > priority {
		return errScoreLocked
	}
	if n.submitted {
		mx := s.mixer()
		if mx.Transport() >= n.at {
			return errors.New("audio: transition already began")
		}
		var controls []mix.Command
		for _, id := range n.part.voices {
			controls = append(controls, mix.Command{Kind: mix.CmdKill, Voice: id})
		}
		if p.current != nil {
			for _, id := range p.current.voices {
				controls = append(controls, mix.Command{Kind: mix.CmdCancelVoiceAutomation, Voice: id})
			}
		}
		if !mx.Schedule(nil, controls, nil) {
			return errScoreBudget
		}
	}
	n.release()
	p.pending = nil
	p.message = ""
	return nil
}

func (p *scorePlayer) prepare(s *Service, rule MusicTransition, priority int, saved *musicState) (err error) {
	mx := s.mixer()
	rate := mx.SampleRate()
	now := mx.Transport()
	target := p.score.section(rule.To)
	if target.ID == "" {
		return fmt.Errorf("audio: unknown section %q", rule.To)
	}
	n := &scorePlan{id: p.id, score: p.score, rule: rule, priority: priority, deadline: now + uint64(rate)*8, at: now}
	defer func() {
		if err != nil {
			n.release()
		}
	}()
	if p.current != nil {
		n.at = p.current.boundary(p.score, rule.Boundary, now, rate)
	}
	fade := rule.Fade
	if rule.Curve == "cut" {
		fade = 0
	}
	cursor := n.at
	add := func(ref ClipRef, stem *MusicStem) error {
		if ref.IsZero() {
			return nil
		}
		c, e := s.m.clip(s.resolver(), ref.ID)
		if e != nil {
			return e
		}
		a := c.Art
		bus, gain := int(BusMusic), c.Gain
		var seek int64
		length := scaleFrames(uint64(a.Frames), a.Rate, rate)
		if c.Mem != nil {
			length = uint64(c.Mem.Frames())
		}
		if stem != nil {
			l := sectionLoop{a.Rate, a.Frames, a.LoopStart, a.LoopEnd}
			if l.end == 0 {
				l.end = l.frames
			}
			n.part.loop = l
			if stem.Output != "" {
				var ok bool
				bus, ok = mx.Bus(stem.Output)
				if !ok {
					return fmt.Errorf("audio: unknown bus %q", stem.Output)
				}
			}
			if saved != nil {
				n.part.offset = scaleFrames(saved.Phase, saved.Rate, rate)
				seek = int64(scaleFrames(saved.Phase, saved.Rate, l.rate))
				if seek >= l.end {
					seek = l.start + (seek-l.start)%(l.end-l.start)
				}
				stem.Enabled = slices.Contains(saved.Enabled, stem.ID)
			}
			gain *= stem.Gain
			if !stem.Enabled {
				gain = 0
			}
			n.part.stems = append(n.part.stems, *stem)
		}
		cue := mix.Cue{PlayParams: mix.PlayParams{Memory: c.Mem, Loop: stem != nil, Gain: gain, Bus: bus, Priority: musicPriority, Pitch: 1}, At: cursor}
		if cursor == n.at {
			cue.FadeIn = fade
			cue.EqualPower = rule.Curve == "crossfade"
		}
		rec := voiceRec{music: true, clip: ref.ID, volume: gain, sentG: gain, clipGain: c.Gain, pitch: 1, bus: Bus(bus), loop: stem != nil, length: c.Seconds}
		if c.Mem == nil {
			cue.Stream, rec.cancel, e = c.streamAt(stem != nil, seek)
			if e != nil {
				return e
			}
		} else if seek > 0 {
			cue.Seek = int64(scaleFrames(uint64(seek), a.Rate, c.Mem.Rate))
		}
		if stem == nil {
			cursor += length
		}
		n.cues = append(n.cues, cue)
		n.records = append(n.records, rec)
		return nil
	}
	if rule.Boundary == "outro" {
		if err = add(p.current.section.Outro, nil); err != nil {
			return err
		}
	}
	if err = add(rule.Bridge, nil); err != nil {
		return err
	}
	if saved == nil {
		if err = add(target.Intro, nil); err != nil {
			return err
		}
	}
	n.part.start, n.part.section = cursor, target
	for _, x := range p.score.Stems {
		if x.Section == target.ID {
			if err = add(x.Clip, &x); err != nil {
				return err
			}
		}
	}
	if p.pending != nil {
		if err = s.CancelSection(priority); err != nil {
			return err
		}
	}
	p.pending = n
	p.failedMusic = ids.AssetID{}
	p.message = ""
	return nil
}

func (n *scorePlan) ready(block int) bool {
	for _, c := range n.cues {
		if st := c.Stream; st != nil {
			have := st.Ring.Len()
			if have == 0 || have < min(st.Ring.Cap(), block*2) && !st.EOF() {
				return false
			}
		}
	}
	return true
}

func (s *Service) updateScore() {
	p := s.score
	if p != nil && p.current != nil && p.pending == nil && p.resumeNext != "" && !s.replaying() && !s.all {
		next := p.resumeNext
		p.resumeNext = ""
		if err := s.PlayScore(p.resumeID, next, p.resumePriority); err != nil {
			p.message = err.Error()
		}
	}
	if p == nil || p.pending == nil || s.all || s.replaying() {
		return
	}
	mx := s.mixer()
	n := p.pending
	now := mx.Transport()
	if !n.submitted {
		if !n.ready(mx.Block()) {
			if now >= n.deadline {
				n.release()
				p.pending = nil
				p.failedMusic = n.id
				p.message = fmt.Sprintf("audio: stream prefill timed out for %q at sample %d, kept the current music", n.rule.To, n.deadline)
			} else {
				p.message = "audio: waiting for the incoming stream"
			}
			return
		}
		if now > n.at {
			at := now
			if p.current != nil {
				at = p.current.boundary(p.score, n.rule.Boundary, now, mx.SampleRate())
			}
			for i := range n.cues {
				n.cues[i].At += at - n.at
			}
			n.part.start += at - n.at
			n.at = at
			p.message = "audio: delayed until the next available boundary"
		}
		var controls []mix.Command
		if p.current != nil {
			for _, id := range p.current.voices {
				fade := n.rule.Fade
				if n.rule.Curve == "cut" {
					fade = 0
				}
				controls = append(controls, mix.Command{Kind: mix.CmdAutomateVoice, Voice: id, At: n.at, Flag: true, Fade: fade, EqualPower: n.rule.Curve == "crossfade"})
			}
		} else if s.music.Valid() {
			controls = append(controls, mix.Command{Kind: mix.CmdKill, Voice: s.music})
		}
		n.part.voices = make([]mix.VoiceID, len(n.cues))
		if !mx.Schedule(n.cues, controls, n.part.voices) {
			p.message = errScoreBudget.Error()
			n.release()
			p.pending = nil
			return
		}
		for i, r := range n.records {
			r.id = n.part.voices[i]
			s.born++
			r.born = s.born
			s.recs = append(s.recs, r)
			if r.loop {
				n.part.ids = append(n.part.ids, r.id)
			}
		}
		n.submitted = true
	}
	if now >= n.at {
		p.switchMix(s.m, n.part.section.Snapshot)
		p.id, p.score = n.id, n.score
		p.current = &n.part
		p.pending = nil
		s.music = p.current.ids[0]
		s.musicClip = p.current.stems[0].Clip.ID
		if p.resumeNext != "" {
			s.updateScore()
		}
	}
}

// Stem changes gain without restarting the loop or seeking the other layers.
func (s *Service) Stem(name string, enabled bool, fade float32) bool {
	s.updateScore()
	p := s.score
	if p == nil || p.current == nil || p.pending != nil && p.pending.submitted {
		return false
	}
	for i, x := range p.current.stems {
		if x.ID != name {
			continue
		}
		id := p.current.ids[i]
		idx := s.find(id)
		if idx < 0 {
			return false
		}
		gain := float32(0)
		if enabled {
			gain = x.Gain * s.recs[idx].clipGain
		}
		if !s.mixer().GainAt(id, 0, gain, fade, false, false) {
			return false
		}
		p.current.stems[i].Enabled = enabled
		return true
	}
	return false
}

type MusicStatus struct {
	PrefillFailure         ids.AssetID
	Section, Next, Message string
	Boundary               uint64
	Waiting                bool
}

func (s *Service) MusicStatus() MusicStatus {
	s.updateScore()
	return s.InspectMusic()
}

// InspectMusic reports the most recently processed queue without advancing it.
func (s *Service) InspectMusic() MusicStatus {
	var result MusicStatus
	if p := s.score; p != nil {
		result.PrefillFailure = p.failedMusic
		result.Message = p.message
		if p.current != nil {
			result.Section = p.current.section.ID
		}
		if n := p.pending; n != nil {
			result.Next = n.rule.To
			result.Boundary = n.at
			result.Waiting = !n.submitted
		}
	}
	return result
}

func (s *Service) holdScore() func(*engine.World) {
	p, id, clip := s.score, s.music, s.musicClip
	var keep []voiceRec
	s.recs = slices.DeleteFunc(s.recs, func(r voiceRec) bool {
		if !r.music || r.stopped {
			return false
		}
		keep = append(keep, r)
		return true
	})
	s.score = nil
	s.music = mix.VoiceID{}
	return func(w *engine.World) {
		if p == nil {
			return
		}
		dst := Of(w)
		if dst == nil || dst.m != s.m || dst.music.Valid() || dst.score != nil {
			p.release()
			for i := range keep {
				s.m.releaseVoice(keep[i].id, OwnerFade, false)
				s.finish(&keep[i], false)
			}
		} else {
			for _, r := range keep {
				dst.born++
				r.born = dst.born
				dst.recs = append(dst.recs, r)
			}
			dst.score, dst.music, dst.musicClip = p, id, clip
		}
		p = nil
		keep = nil
	}
}

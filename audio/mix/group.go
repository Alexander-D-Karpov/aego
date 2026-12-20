package mix

// Cue starts one recording at a transport position. Seek is an optional frame in decoded memory.
type Cue struct {
	PlayParams
	At         uint64
	Seek       int64
	EqualPower bool
}

// Schedule publishes all commands together to the single-consumer queue. It never steals a playing voice.
func (m *Mixer) Schedule(cues []Cue, controls []Command, ids []VoiceID) bool {
	if len(cues) != len(ids) || len(cues) > len(m.voices) || len(controls) > len(m.cmds.q.buf) {
		return false
	}
	available := m.hfree.len() + len(m.spare)
	if len(cues) > 0 && len(m.handles)-available+len(cues) > len(m.voices) {
		return false
	}
	for _, cmd := range controls {
		switch cmd.Kind {
		case CmdKill, CmdCancelVoiceAutomation:
		case CmdAutomateVoice:
			if !(cmd.Gain >= 0 && cmd.Gain <= 4 && cmd.Fade >= 0 && cmd.Fade <= 60) || cmd.Flag && cmd.Gain != 0 {
				return false
			}
		default:
			return false
		}
	}
	n := len(controls) + len(cues)
	rate := float64(m.SampleRate())
	for _, c := range cues {
		if c.Bus < 0 || c.Bus >= m.BusCount() || !(c.Gain >= 0 && c.Gain <= 4 && c.FadeIn >= 0 && c.FadeIn <= 60) || c.Memory == nil && c.Stream == nil || c.Memory != nil && c.Stream != nil {
			return false
		}
		if c.Memory != nil {
			p := c.Memory
			if p.Rate <= 0 || float64(p.Rate) > MaxRateRatio*rate || p.Channels < 1 || p.Channels > 2 || p.Frames() == 0 || c.Seek < 0 || c.Seek >= p.Frames() {
				return false
			}
			if c.Seek != 0 {
				n++
			}
		} else if c.Seek != 0 || c.Stream.Rate <= 0 || float64(c.Stream.Rate) > MaxRateRatio*rate || c.Stream.Channels < 1 || c.Stream.Channels > 2 {
			return false
		}
	}
	q := &m.cmds
	tail := q.q.tail.Load()
	if n > len(q.q.buf)-q.Len() {
		return false
	}
	if q.remote != nil {
		for {
			used := q.remote.Load()
			if int(used)+n > len(q.q.buf) {
				return false
			}
			if q.remote.CompareAndSwap(used, used+int32(n)) {
				break
			}
		}
	}
	put := func(cmd Command) { q.q.buf[tail&q.q.mask] = cmd; tail++ }
	for _, cmd := range controls {
		put(cmd)
	}
	for i, c := range cues {
		id := m.Reserve()
		ids[i] = id
		put(Command{Kind: CmdPlay, Voice: id, At: c.At, EqualPower: c.EqualPower, Bus: int32(c.Bus), Memory: c.Memory, Stream: c.Stream, Gain: c.Gain, Pan: c.Pan, Pitch: c.Pitch, Fade: c.FadeIn, Priority: c.Priority, Flag: c.Loop})
		if c.Seek != 0 {
			put(Command{Kind: CmdSeekMemory, Voice: id, Frame: c.Seek})
		}
	}
	q.q.tail.Store(tail)
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return true
}

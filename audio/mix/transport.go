package mix

type scheduledGain struct {
	at          uint64
	gain, fade  float32
	stop, power bool
}

// Transport counts mixed or skipped stereo frames, excluding PauseAll.
func (m *Mixer) Transport() uint64 { return m.transport.Load() }

func (m *Mixer) advanceTransport(n int) {
	m.clock += uint64(n)
	if !m.paused {
		m.transport.Add(uint64(n))
	}
}

// GainAt replaces the pending gain change for one voice. Zero fade cuts exactly at the boundary.
func (m *Mixer) GainAt(id VoiceID, at uint64, gain, fade float32, stop, power bool) bool {
	return m.Live(id) && gain >= 0 && gain <= 4 && fade >= 0 && fade <= 60 && (!stop || gain == 0) &&
		m.cmds.Push(Command{Kind: CmdAutomateVoice, Voice: id, At: at, Gain: gain, Fade: fade, Flag: stop, EqualPower: power})
}

func (m *Mixer) CancelGain(id VoiceID) bool {
	return m.Live(id) && m.cmds.Push(Command{Kind: CmdCancelVoiceAutomation, Voice: id})
}

func (m *Mixer) cancelAutomation(v *voice) {
	if v.pending.at != 0 {
		m.scheduled--
		v.pending = scheduledGain{}
	}
}

func (m *Mixer) automateVoice(v *voice, c *Command) {
	if c.Kind == CmdCancelVoiceAutomation {
		m.cancelAutomation(v)
		return
	}
	if v.stopping || !(c.Gain >= 0 && c.Gain <= 4 && c.Fade >= 0 && c.Fade <= 60) || c.Flag && c.Gain != 0 {
		return
	}
	m.cancelAutomation(v)
	p := scheduledGain{at: c.At, gain: c.Gain, fade: c.Fade, stop: c.Flag, power: c.EqualPower}
	if p.at <= m.Transport() {
		m.transition(v, p)
		return
	}
	v.pending = p
	m.scheduled++
}

func (m *Mixer) transition(v *voice, p scheduledGain) {
	v.stopping = p.stop
	if p.stop && (p.fade == 0 || v.start != 0 || v.state == voicePaused) {
		m.end(m.find(v.id), EvFinished)
		return
	}
	v.rampTo(p.gain, float64(p.fade)*m.rate)
	if p.power {
		v.powerFrom, v.powerFrames = v.gain, v.ramp
	}
}

// Split only at scheduled boundaries. A mixer without pending changes uses the ordinary full block.
func (m *Mixer) span(n int) int {
	if n <= 0 || m.scheduled == 0 || m.paused {
		return n
	}
	now := m.Transport()
	next := uint64(n)
	for i := range m.voices {
		v := &m.voices[i]
		if v.start != 0 {
			if v.start > now {
				next = min(next, v.start-now)
			} else {
				v.start = 0
				m.scheduled--
				m.handles[v.id.Index].started.Store(true)
			}
		}
		if v.pending.at != 0 {
			if v.pending.at > now {
				next = min(next, v.pending.at-now)
			} else {
				p := v.pending
				m.cancelAutomation(v)
				m.transition(v, p)
			}
		}
	}
	return int(next)
}

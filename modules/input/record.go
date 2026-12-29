package input

import (
	"math"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

const recordHeader = "aeinput 2"
const legacyRecordHeader = "aeinput 1"

type RecordMeta struct {
	Project string
	Seed    uint64
	FixedHz float64
}

type frameSample struct {
	frame                   uint32
	slot                    uint32
	down, pressed, released bool
	v                       mathx.Vec2
}

type Recording struct {
	content ids.ContentSet
	commandTrack
	hasCommandTrack         bool
	seats                   seatTrack
	meta                    RecordMeta
	start                   uint64
	frames                  uint32
	players                 int
	actions                 []string
	samples                 []frameSample
	last                    []frameSample
	fixedTrack              bool
	tick                    uint32
	fixedSamples, fixedLast []frameSample
}

type replay struct {
	commandTrack
	seats        seatTrack
	legacyMenu   bool
	live         *lobby
	devices      [MaxPlayers]int8
	assignments  [MaxPlayers]uint8
	fixedTrack   bool
	tick         uint32
	fixedSamples []frameSample
	fixedNext    int
	samples      []frameSample
	next         int
	start        uint64
}

func (s *Service) actionNames() []string {
	out := make([]string, len(s.cfg.Actions))
	for i, a := range s.cfg.Actions {
		out[i] = a.Name
	}
	return out
}

func (s *Service) Record(m RecordMeta) {
	s.rec = &Recording{content: s.world.ContentSet(), fixedTrack: true, fixedLast: make([]frameSample, len(s.states)), meta: m, start: s.frame, players: s.players, actions: s.actionNames(), last: make([]frameSample, len(s.states))}
}

func (s *Service) Recording() bool {
	return s.rec != nil
}

func (s *Service) StopRecording() []byte {
	data, _ := s.FinishRecording()
	return data
}

// FinishRecording reports an incomplete capture instead of returning a partial replay.
func (s *Service) FinishRecording() ([]byte, error) {
	r := s.rec
	s.rec = nil
	if r == nil {
		return nil, recErr("no recording in progress")
	}
	if r.overflow {
		return nil, recErr("command or seat track is incomplete")
	}
	return r.Encode(), nil
}

func (r *Recording) capture(s *Service) {
	f := uint32(s.frame - r.start)
	r.frames = f
	r.recordSeats(s, f, false)
	r.samples = captureSamples(s.states, r.last, r.samples, f, false)
}

func captureSamples(states []state, last, samples []frameSample, sequence uint32, fixed bool) []frameSample {
	for i := range states {
		st := &states[i]
		x := frameSample{frame: sequence, slot: uint32(i), down: st.down, pressed: st.pressed, released: st.released, v: st.value}
		if fixed {
			x.down, x.pressed, x.released, x.v = st.fDown, st.fPressed, st.fReleased, st.fValue
		}
		if !x.pressed && !x.released && x.down == last[i].down && x.v == last[i].v {
			continue
		}
		samples = append(samples, x)
		last[i] = x
	}
	return samples
}

func flags(x frameSample) uint64 {
	var f uint64
	if x.down {
		f |= 1
	}
	if x.pressed {
		f |= 2
	}
	if x.released {
		f |= 4
	}
	return f
}

// Meta describes an input file without starting playback.
func (r *Recording) Meta() RecordMeta { return r.meta }

func (r *Recording) Encode() []byte {
	if r.overflow {
		return nil
	}
	header := legacyRecordHeader
	if r.fixedTrack {
		header = recordHeader
		if r.hasCommandTrack || len(r.commands) > 0 {
			header = commandHeader
		}
		if len(r.seats.frames) > 0 || len(r.seats.ticks) > 0 {
			header = seatHeader
		}
	}
	b := []byte(header + "\n")
	b = append(b, "project "+r.meta.Project+"\n"...)
	if r.content != (ids.ContentSet{}) {
		b = append(b, "content "+r.content.Compatibility+" "+r.content.Generation+"\n"...)
	}
	b = append(b, "seed "...)
	b = strconv.AppendUint(b, r.meta.Seed, 10)
	b = append(b, "\nfixedHz "...)
	b = strconv.AppendFloat(b, r.meta.FixedHz, 'g', -1, 64)
	b = append(b, "\nplayers "...)
	b = strconv.AppendInt(b, int64(r.players), 10)
	b = append(b, "\nactions "+strings.Join(r.actions, " ")+"\nframes "...)
	b = strconv.AppendUint(b, uint64(r.frames), 10)
	b = append(b, '\n')
	b = appendSamples(b, 's', r.samples)
	b = appendSamples(b, 't', r.fixedSamples)
	b = appendSeats(b, 'l', r.seats.frames)
	b = appendSeats(b, 'j', r.seats.ticks)
	return r.commandTrack.encode(b)
}

func appendSamples(b []byte, kind byte, samples []frameSample) []byte {
	for _, x := range samples {
		b = append(b, kind, ' ')
		b = strconv.AppendUint(b, uint64(x.frame), 10)
		b = append(b, ' ')
		b = strconv.AppendUint(b, uint64(x.slot), 10)
		b = append(b, ' ')
		b = strconv.AppendUint(b, flags(x), 10)
		b = append(b, ' ')
		b = strconv.AppendUint(b, uint64(math.Float32bits(x.v.X)), 16)
		b = append(b, ' ')
		b = strconv.AppendUint(b, uint64(math.Float32bits(x.v.Y)), 16)
		b = append(b, '\n')
	}
	return b
}

func recErr(msg string) error {
	return errs.New(errs.EngineModule, "input recording: "+msg)
}

func DecodeRecording(data []byte) (*Recording, error) {
	lines := strings.Split(string(data), "\n")
	v4 := strings.TrimSpace(lines[0]) == seatHeader
	if !v4 && (strings.TrimSpace(lines[0]) != commandHeader && strings.TrimSpace(lines[0]) != recordHeader && strings.TrimSpace(lines[0]) != legacyRecordHeader) {
		return nil, recErr("unsupported aeinput header")
	}
	v3 := v4 || strings.TrimSpace(lines[0]) == commandHeader
	r := &Recording{hasCommandTrack: v3, fixedTrack: v3 || strings.TrimSpace(lines[0]) == recordHeader}
	for i, l := range lines[1:] {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		if len(f) < 2 && f[0] != "project" && f[0] != "actions" {
			return nil, recErr("incomplete " + f[0] + " line")
		}
		var err error
		switch f[0] {
		case "project":
			r.meta.Project = strings.TrimSpace(strings.TrimPrefix(l, "project"))
		case "content":
			if len(f) != 3 || r.content != (ids.ContentSet{}) {
				return nil, recErr("invalid content header")
			}
			r.content = ids.ContentSet{Compatibility: f[1], Generation: f[2]}
			if !r.content.Valid() {
				return nil, recErr("invalid content identity")
			}
		case "seed":
			r.meta.Seed, err = strconv.ParseUint(f[1], 10, 64)
		case "fixedHz":
			r.meta.FixedHz, err = strconv.ParseFloat(f[1], 64)
		case "players":
			r.players, err = strconv.Atoi(f[1])
		case "actions":
			r.actions = f[1:]
		case "frames":
			var n uint64
			n, err = strconv.ParseUint(f[1], 10, 32)
			r.frames = uint32(n)
		case "l", "j":
			if !v4 || len(f) != 2 {
				return nil, recErr("unexpected seat record")
			}
			if err := r.decodeSeat(f[0], f[1]); err != nil {
				return nil, err
			}
		case "c":
			if !v3 || len(f) != 2 {
				return nil, recErr("unexpected command")
			}
			if err := r.commandTrack.decode(f[1]); err != nil {
				return nil, err
			}
		case "s", "t":
			if f[0] == "t" && !r.fixedTrack {
				return nil, recErr("unexpected fixed tick sample")
			}
			if len(f) != 6 {
				return nil, recErr("line " + strconv.Itoa(i+2) + " is malformed")
			}
			var x frameSample
			fr, e1 := strconv.ParseUint(f[1], 10, 32)
			sl, e2 := strconv.ParseUint(f[2], 10, 32)
			fl, e3 := strconv.ParseUint(f[3], 10, 8)
			xb, e4 := strconv.ParseUint(f[4], 16, 32)
			yb, e5 := strconv.ParseUint(f[5], 16, 32)
			for _, e := range []error{e1, e2, e3, e4, e5} {
				if e != nil {
					return nil, recErr("line " + strconv.Itoa(i+2) + ": " + e.Error())
				}
			}
			x.frame, x.slot = uint32(fr), uint32(sl)
			x.down, x.pressed, x.released = fl&1 != 0, fl&2 != 0, fl&4 != 0
			x.v = mathx.Vec2{X: math.Float32frombits(uint32(xb)), Y: math.Float32frombits(uint32(yb))}
			if f[0] == "t" {
				r.fixedSamples = append(r.fixedSamples, x)
			} else {
				r.samples = append(r.samples, x)
			}
		default:
			return nil, recErr("unknown line " + f[0])
		}
		if err != nil {
			return nil, recErr(err.Error())
		}
	}
	if v4 {
		if len(r.seats.frames)+len(r.seats.ticks) == 0 {
			return nil, recErr("missing seat records")
		}
		for _, row := range r.seats.frames {
			if row.Step > r.frames || row.State.Count != r.players {
				return nil, recErr("invalid seat frame")
			}
		}
		for _, row := range r.seats.ticks {
			if row.State.Count != r.players {
				return nil, recErr("invalid seat tick")
			}
		}
	}
	if err := r.checkCommands(); err != nil {
		return nil, err
	}
	return r, nil
}

func (s *Service) Replay(data []byte) (RecordMeta, error) {
	r, err := DecodeRecording(data)
	if err != nil {
		return RecordMeta{}, err
	}
	if r.content != (ids.ContentSet{}) && r.content != s.world.ContentSet() {
		return r.meta, recErr("restore the matching game packages before replaying this recording")
	}
	if r.players != s.players {
		return r.meta, recErr("recorded with " + strconv.Itoa(r.players) + " players, the project has " + strconv.Itoa(s.players))
	}
	oldN, n := len(r.actions), len(s.cfg.Actions)
	remap := make([]int, oldN)
	for i, name := range r.actions {
		ai, ok := s.acts[name]
		if !ok {
			return r.meta, recErr("names action " + name + ", which the project does not declare")
		}
		remap[i] = ai
	}
	for _, samples := range [][]frameSample{r.samples, r.fixedSamples} {
		for i, x := range samples {
			if oldN == 0 || uint64(x.slot) >= uint64(oldN)*uint64(r.players) {
				return r.meta, recErr("sample slot is out of range")
			}
			p, a := int(x.slot)/oldN, int(x.slot)%oldN
			samples[i].slot = uint32(p*n + remap[a])
		}
	}
	for _, rows := range [][]seatChange{r.seats.frames, r.seats.ticks} {
		for _, row := range rows {
			if s.lobby != nil && row.State.Mode != s.lobby.mode {
				return r.meta, recErr("recording requires a different lobby mode")
			}
		}
	}
	s.StopReplay()
	for i := range s.states {
		st := &s.states[i]
		*st = state{pressAt: math.Inf(-1)}
	}
	s.inj = s.inj[:0]
	var live *lobby
	if s.lobby != nil {
		l := *s.lobby
		live = &l
	}
	_, explicitMenu := s.acts[inputactions.Menu.Name()]
	s.play = &replay{legacyMenu: !r.hasCommandTrack && !explicitMenu, live: live, devices: s.device, assignments: s.devs, seats: r.seats, commandTrack: r.commandTrack, fixedTrack: r.fixedTrack, fixedSamples: r.fixedSamples, samples: r.samples, start: s.frame}
	return r.meta, nil
}

func (s *Service) Replaying() bool {
	return s.play != nil
}

func (s *Service) StopReplay() {
	if r := s.play; r != nil && (s.lobby != nil || r.live != nil) {
		s.restoreLobby(r.live)
		s.device, s.devs = r.devices, r.assignments
		for p := range s.players {
			s.flushSeat(p)
			if s.lobby != nil {
				s.lobby.changed[p] = true
				s.lobby.blocked[p] = true
			}
		}
	}
	s.play = nil
}

func (s *Service) replayFrame(router inputactions.Router) {
	r := s.play
	f := uint32(s.frame - r.start)
	for r.next < len(r.samples) && r.samples[r.next].frame <= f {
		x := r.samples[r.next]
		st := &s.states[x.slot]
		st.down, st.value = x.down, x.v
		st.pressed, st.released = x.pressed, x.released
		r.next++
		// Old recordings store Pause before document routing. Only translate that edge, never live input or a command track.
		if x.pressed && r.legacyMenu && s.cfg.Actions[int(x.slot)%len(s.cfg.Actions)].Name == "Pause" {
			if m, ok := router.(inputactions.MenuToggle); ok && m.ToggleMenu(int(x.slot)/len(s.cfg.Actions)) {
				st.pressed = false
			}
		}
	}
}

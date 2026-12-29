package input

import (
	"sort"

	"go.akarpov.ru/aego/contracts/inputactions"
)

// Fixed history belongs to the live editor session and survives a keyframe restore.
type fixedHistory struct {
	*Service
	unsupported    bool
	pending        []inputactions.Command
	track          commandTrack
	last, samples  []frameSample
	until, invalid uint64
	reason         string
}

func (s *Service) StartFixedHistory() inputactions.FixedHistory {
	h := &fixedHistory{Service: s, last: make([]frameSample, len(s.states))}
	s.history = h
	return h
}

func (h *fixedHistory) Recording() bool { return true }
func (h *fixedHistory) RecordCommand(c inputactions.Command) {
	h.unsupported = true
	h.Service.RecordCommand(c)
}

// A simultaneous explicit recording has its own time origin and retains its existing policy.
func (h *fixedHistory) RecordButton(c inputactions.Command) {
	h.Service.RecordCommand(c)
	if h.unsupported {
		return
	}
	if c.Payload != "" || c.Action == "" || !c.Source.IsZero() || len(h.pending) >= maxTickCommands || len(c.Action) > 4096 || c.Player >= h.players {
		h.unsupported = true
		return
	}
	h.pending = append(h.pending, c)
}

func (h *fixedHistory) commandEnd(tick uint64) int {
	return sort.Search(len(h.track.commands), func(i int) bool { return uint64(h.track.commands[i].Tick) > tick })
}

// Rewinding cuts commands at the same boundary as fixed input, including the sequence and byte budgets.
func (h *fixedHistory) cutCommands(tick uint64) {
	end := h.commandEnd(tick)
	if end == len(h.track.commands) {
		return
	}
	prev := h.track.commands
	h.track = commandTrack{commands: prev[:0]}
	for _, c := range prev[:end] {
		if err := h.track.append(c); err != nil {
			h.reject(uint64(c.Tick), "invalid retained command")
			break
		}
	}
	clear(prev[end:])
}

func (h *fixedHistory) reject(tick uint64, reason string) {
	if h.invalid == 0 || tick < h.invalid {
		h.invalid, h.reason = tick, reason
	}
}

func (h *fixedHistory) ObserveTick(tick uint64) {
	s := h.Service
	defer func() { clear(h.pending); h.pending = h.pending[:0]; h.unsupported = false }()
	if tick == 0 || s.world.Replaying() {
		return
	}
	if h.invalid != 0 && tick <= h.invalid {
		h.invalid, h.reason = 0, ""
	}
	if tick <= h.until {
		h.cutCommands(tick - 1)
		h.samples = h.through(tick - 1)
		clear(h.last)
		for _, x := range h.samples {
			h.last[x.slot] = x
		}
		h.until = tick - 1
	}
	if tick > 36000 || tick != h.until+1 || len(s.states) != len(h.last) || h.invalid != 0 {
		return
	}
	if s.lobby != nil || s.play != nil {
		h.reject(tick, "the selected input requires seat or replay state")
		return
	}
	if h.unsupported {
		h.reject(tick, "only UI buttons without a payload can be saved from Play history")
		return
	}
	for _, c := range h.pending {
		c.Tick = uint32(tick)
		if err := h.track.append(c); err != nil {
			h.cutCommands(tick - 1)
			h.reject(tick, "invalid or oversized UI command history")
			return
		}
	}
	h.samples = captureSamples(s.states, h.last, h.samples, uint32(tick), true)
	if len(h.samples) > 32768 {
		h.reject(tick, "scenario input budget exceeded")
		return
	}
	h.until = tick
}

func (h *fixedHistory) through(tick uint64) []frameSample {
	n := sort.Search(len(h.samples), func(i int) bool { return uint64(h.samples[i].frame) > tick })
	return h.samples[:n]
}

func (h *fixedHistory) Prefix(project string, seed uint64, hz, ticks int) ([]byte, error) {
	if h.invalid != 0 && uint64(ticks) >= h.invalid {
		return nil, recErr(h.reason)
	}
	if ticks < 1 || uint64(ticks) > h.until || hz < 1 || hz > 240 || seed == 0 || project == "" {
		return nil, recErr("incomplete fixed input history")
	}
	rows := h.through(uint64(ticks))
	// A scenario runs a single frame per tick. Both readers must see the same edges.
	r := Recording{content: h.world.ContentSet(), meta: RecordMeta{Project: project, Seed: seed, FixedHz: float64(hz)}, players: h.players, actions: h.actionNames(), fixedTrack: true, hasCommandTrack: true, frames: uint32(ticks), samples: rows, fixedSamples: rows}
	r.commands = h.track.commands[:h.commandEnd(uint64(ticks))]
	data := r.Encode()
	if len(data) == 0 || len(data) > 1<<20 {
		return nil, recErr("scenario input exceeds 1 MiB")
	}
	return data, nil
}

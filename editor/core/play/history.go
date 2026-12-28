package play

import (
	"reflect"
	"time"
	"unsafe"

	"go.akarpov.ru/aego/contracts/inputactions"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/platform/input"
)

const DefaultHistoryLimit = 256 << 20

const (
	stepNone uint8 = iota
	stepFixed
	stepFrame
)

type frameRec struct {
	loop        persistence.LoopPosition
	mono        float64
	dt          float64
	scale       float64
	tick        uint64
	hitstop     int32 // One-based index of the most recent control change.
	input       int32
	brk         int32
	externalEnd int32
	paused      bool
	step        uint8
}

type controls struct {
	clock.HitstopState
	pauses clock.PauseState
}

// SceneMark is the first frame at which the destination is active.
type SceneMark struct {
	Frame    int
	From, To string
}

type recording struct {
	saved      [32]byte
	savedFrame int
	expected   []engine.StateSection
	fixed      *tickTrace
	actions    inputactions.FixedHistory
	testSource bool
	scenes     []sceneStart
	marks      []SceneMark
	sceneBytes int

	data          []byte
	name          string
	frames        []frameRec
	inputs        []input.State
	hitstops      []controls
	hitBytes      int
	externals     []engine.ExternalResult
	externalBytes int
	bytes         int
	limit         int
	end           int
	why           string
}

var (
	externalSize = int(unsafe.Sizeof(engine.ExternalResult{}))
	frameSize    = int(unsafe.Sizeof(frameRec{}))
	inputSize    = int(unsafe.Sizeof(input.State{}))
	hitSize      = int(unsafe.Sizeof(controls{}))
)

func newHistory(data []byte, name string, limit int) *recording {
	if limit <= 0 {
		limit = DefaultHistoryLimit
	}
	return &recording{data: data, name: name, limit: limit, end: -1, bytes: len(data)}
}

func (h *recording) usable() int {
	if h.end >= 0 {
		return h.end
	}
	return len(h.frames)
}

func (h *recording) cut(why string) {
	h.cutAt(len(h.frames), why)
}

func (h *recording) cutAt(n int, why string) {
	if h.end < 0 || n < h.end {
		h.end, h.why = n, why
	}
}

func (h *recording) truncate(n int) {
	if n < h.savedFrame {
		h.saved, h.savedFrame = [32]byte{}, 0
	}
	end := h.externalEnd(n)
	for _, e := range h.externals[end:] {
		h.externalBytes -= externalSize + len(e.Key)
	}
	clear(h.externals[end:])
	h.externals = h.externals[:end]
	if h.fixed != nil {
		h.fixed.sums = h.fixed.sums[:h.tickCount(n)*len(h.fixed.owners)]
	}
	h.frames = h.frames[:n]
	for len(h.marks) > 0 && h.marks[len(h.marks)-1].Frame > n {
		i := len(h.marks) - 1
		h.sceneBytes -= h.scenes[i+1].cost()
		clear(h.scenes[i+1:])
		clear(h.marks[i:])
		h.scenes = h.scenes[:i+1]
		h.marks = h.marks[:i]
	}
	keep, hitCount := 0, 0
	if n > 0 {
		keep = int(h.frames[n-1].input) + 1
		hitCount = int(h.frames[n-1].hitstop)
	}
	h.inputs = h.inputs[:keep]
	for i := hitCount; i < len(h.hitstops); i++ {
		h.hitBytes -= hitSize + h.hitstops[i].OwnerBytes()
	}
	clear(h.hitstops[hitCount:])
	h.hitstops = h.hitstops[:hitCount]
	if h.end > n {
		h.end, h.why = -1, ""
	}
	h.bytes = len(h.data) + h.sceneBytes + n*frameSize + keep*inputSize + h.hitBytes + h.externalBytes + h.fixed.size()
}

func (h *recording) externalEnd(n int) int {
	if n == 0 {
		return 0
	}
	return int(h.frames[n-1].externalEnd)
}

func (h *recording) appendExternals(events []engine.ExternalResult, err error) {
	n := len(h.frames)
	if err != nil {
		h.cutAt(n-1, err.Error())
		return
	}
	cost := len(events) * externalSize
	for _, e := range events {
		cost += len(e.Key)
	}
	if cost > h.limit-h.bytes || len(h.externals) > 1<<31-1-len(events) {
		h.cutAt(n-1, "the external results reached the history limit")
		return
	}
	h.bytes += cost
	h.externalBytes += cost
	h.externals = append(h.externals, events...)
	h.frames[n-1].externalEnd = int32(len(h.externals))
}

func (h *recording) add(dt float64, t *clock.Time, step uint8, in *input.State) bool {
	if h.end >= 0 {
		return false
	}
	hits := controls{t.Hitstops(), t.Pauses()}
	var prev controls
	if n := len(h.hitstops); n > 0 {
		prev = h.hitstops[n-1]
	}
	extra := frameSize
	hitCost := 0
	if hits != prev {
		hitCost = hitSize + hits.OwnerBytes()
		extra += hitCost
	}
	idx := len(h.inputs) - 1
	newInput := idx < 0 || !reflect.DeepEqual(&h.inputs[idx], in)
	if newInput {
		extra += inputSize
	}
	if extra > h.limit-h.bytes {
		h.cut("the history reached its memory limit")
		return false
	}
	if newInput {
		h.inputs = append(h.inputs, *in)
		idx++
		h.bytes += inputSize
	}
	if hitCost > 0 {
		h.hitstops = append(h.hitstops, hits)
		h.hitBytes += hitCost
		h.bytes += hitCost
	}
	h.frames = append(h.frames, frameRec{externalEnd: int32(len(h.externals)), dt: dt, scale: t.BaseScale(), paused: t.ManualPaused(), step: step, input: int32(idx), hitstop: int32(len(h.hitstops)), mono: t.Monotonic()})
	h.bytes += frameSize
	return true
}

type Timeline struct {
	Scenes []SceneMark // Read-only until Play changes.

	Frames   int
	Cursor   int
	Usable   int
	Floor    int
	Keys     int
	KeyBytes int
	Bytes    int
	KeyEvery uint64
	// Cached and CacheBytes are the transient keys kept for scrubbing (D346).
	Cached     int
	CacheBytes int
	LastKey    int
	KeyTime    time.Duration
	Tick       uint64
	Why        string
	Blocked    string
	KeysOff    string
	Beyond     bool
}

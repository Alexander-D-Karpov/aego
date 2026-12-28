package trace

import (
	"io"
	"slices"
	"strconv"
	"time"
)

type CallContext struct {
	Generation, Frame, Tick uint64
	Phase                   string
	Paused                  bool
}

type Call struct {
	CallContext
	SourceHash                     [32]byte
	Name, File                     string
	Line, Column                   int
	ID, Parent, Owner, Coroutine   uint64
	Instructions                   uint64
	Depth                          int
	Start, Total, Self             time.Duration
	Host, Truncated                bool
	Yielded, Resumed, MatchedYield bool
	Suspended, DebugWait           time.Duration
}

type activeCall struct {
	call     Call
	left     uint64
	children time.Duration
}

// Calls is a bounded, single-owner recording. Only completed calls enter the ring.
type Calls struct {
	sleeping           map[uint64]int
	Context            CallContext
	now                func() time.Duration
	stack              []activeCall
	buf                []Call
	head, count        int
	ignored            int
	paused             bool
	at, wait           time.Duration
	sequence, revision uint64
	Dropped, Truncated uint64
}

func NewCalls(size int, now func() time.Duration) *Calls {
	if now == nil {
		base := time.Now()
		now = func() time.Duration { return time.Since(base) }
	}
	return &Calls{buf: make([]Call, min(max(1, size), 65536)), stack: make([]activeCall, 0, 32), now: now}
}
func (c *Calls) Depth() int       { return len(c.stack) + c.ignored }
func (c *Calls) Revision() uint64 { return c.revision }
func (c *Calls) Pause() {
	if !c.paused {
		c.paused = true
		c.at = c.now()
	}
}
func (c *Calls) Resume() {
	if c.paused {
		elapsed := max(0, c.now()-c.at)
		c.wait += elapsed
		if n := len(c.stack); n != 0 && c.ignored == 0 {
			c.stack[n-1].call.DebugWait += elapsed
		}
		c.paused = false
	}
}
func (c *Calls) clock() time.Duration {
	if c.paused {
		return c.at - c.wait
	}
	return c.now() - c.wait
}
func (c *Calls) Begin(call Call, left uint64) {
	if len(c.stack) >= 512 {
		c.ignored++
		c.Dropped++
		return
	}
	c.sequence++
	call.CallContext = c.Context
	call.ID, call.Start, call.Depth = c.sequence, c.clock(), len(c.stack)
	if call.Resumed {
		if at, ok := c.sleeping[call.Coroutine]; ok {
			prev := &c.buf[at]
			if prev.Generation == call.Generation && prev.Owner == call.Owner {
				call.Suspended = max(0, call.Start-prev.Start-prev.Total)
				call.MatchedYield = true
			}
			delete(c.sleeping, call.Coroutine)
		}
	}
	if call.Depth > 0 {
		call.Parent = c.stack[call.Depth-1].call.ID
	}
	c.stack = append(c.stack, activeCall{call: call, left: left})
}
func (c *Calls) Yield(left uint64) {
	if n := len(c.stack); n > 0 && c.ignored == 0 {
		c.stack[n-1].call.Yielded = true
	}
	c.End(left, false)
}

func (c *Calls) End(left uint64, truncated bool) {
	if c.ignored > 0 {
		c.ignored--
		return
	}
	i := len(c.stack) - 1
	if i < 0 {
		return
	}
	a := c.stack[i]
	c.stack[i] = activeCall{}
	c.stack = c.stack[:i]
	call := a.call
	call.Total = max(0, c.clock()-call.Start)
	call.Self = max(0, call.Total-a.children)
	if a.left >= left {
		call.Instructions = a.left - left
	}
	call.Truncated = truncated
	if truncated {
		c.Truncated++
	}
	if i > 0 {
		c.stack[i-1].children += call.Total
	}
	if c.count == len(c.buf) {
		c.Dropped++
	} else {
		c.count++
	}
	// A suspended interval lives only as long as its yield remains in the ring.
	if old := c.buf[c.head]; old.Yielded && c.sleeping[old.Coroutine] == c.head {
		delete(c.sleeping, old.Coroutine)
	}
	if call.Yielded {
		if c.sleeping == nil {
			c.sleeping = make(map[uint64]int)
		}
		c.sleeping[call.Coroutine] = c.head
	}
	c.buf[c.head] = call
	c.head = (c.head + 1) % len(c.buf)
	c.revision++
}

func (c *Calls) Snapshot(dst []Call) []Call {
	dst = dst[:0]
	if c == nil {
		return dst
	}
	if c.count == len(c.buf) {
		dst = append(dst, c.buf[c.head:]...)
	}
	dst = append(dst, c.buf[:c.head]...)
	slices.SortFunc(dst, func(a, b Call) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return dst
}

// WriteCallTrace keeps stable local labels within a capture without exporting author names or paths.
func WriteCallTrace(w io.Writer, calls []Call, dropped uint64) error {
	t := New(Options{})
	var frames []Frame
	names := map[string]ZoneID{}
	for _, c := range calls {
		if len(frames) == 0 || frames[len(frames)-1].FrameID != c.Frame {
			frames = append(frames, Frame{Index: uint64(len(frames) + 1), FrameID: c.Frame, FirstTick: c.Tick, LastTick: c.Tick, Start: int64(c.Start)})
		}
		f := &frames[len(frames)-1]
		f.LastTick = max(f.LastTick, c.Tick)
		id, ok := names[c.Name]
		if !ok {
			label := "script "
			if c.Host {
				label = "host "
			}
			id = t.Zone(label + strconv.Itoa(len(names)+1))
			names[c.Name] = id
		}
		off := int64(c.Start) - f.Start
		if off < 0 || off > 1<<32-1 || c.Total < 0 || c.Total > 1<<32-1 || c.Depth > 255 {
			dropped++
			continue
		}
		f.Dur = max(f.Dur, off+int64(c.Total))
		f.Events = append(f.Events, Event{Zone: id, Depth: uint8(c.Depth), Start: uint32(off), Dur: uint32(c.Total)})
	}
	if len(frames) > 0 {
		frames[0].Dropped = uint32(min(dropped, 1<<32-1))
	}
	return WriteChrome(w, t, frames)
}

// Each visits completed intervals in completion order without copying the ring.
func (c *Calls) Each(visit func(Call)) {
	if c.count == len(c.buf) {
		for i := c.head; i < len(c.buf); i++ {
			visit(c.buf[i])
		}
	}
	for i := 0; i < c.head; i++ {
		visit(c.buf[i])
	}
}

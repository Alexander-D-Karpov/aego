package trace

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestBoundedCallsExcludeDebuggerPause(t *testing.T) {
	var now time.Duration
	p := NewCalls(2, func() time.Duration { return now })
	p.Context = CallContext{Frame: 10, Tick: 137, Phase: "fixed", Generation: 5}
	c := Call{Name: "privateSymbol", File: "privatePath.aes", Owner: 98765}
	p.Begin(c, 100)
	now += time.Millisecond
	p.Pause()
	now += time.Hour
	p.Resume()
	p.Begin(c, 90)
	now += time.Millisecond
	p.End(80, false)
	now += time.Millisecond
	p.End(70, false)
	rows := p.Snapshot(nil)
	if len(rows) != 2 || rows[0].Self != 2*time.Millisecond || rows[0].Total != 3*time.Millisecond || rows[0].Tick != 137 {
		t.Fatal(rows)
	}
	p.Begin(c, 100)
	p.End(70, true)
	rows = p.Snapshot(rows)
	if p.Dropped != 1 || p.Truncated != 1 || len(rows) != 2 || rows[0].ID != 1 || rows[1].ID != 3 {
		t.Fatal(p, rows)
	}
	var buf bytes.Buffer
	if err := WriteCallTrace(&buf, rows, p.Dropped); err != nil || !json.Valid(buf.Bytes()) || bytes.Contains(buf.Bytes(), []byte("private")) || bytes.Contains(buf.Bytes(), []byte("98765")) {
		t.Fatal(err, buf.String())
	}
}

func TestWaitBoundaries(t *testing.T) {
	var now time.Duration
	p := NewCalls(2, func() time.Duration { return now })
	for i := uint64(1); i <= 20; i++ {
		p.Begin(Call{Coroutine: i}, 5)
		p.Yield(4)
		now += time.Millisecond
	}
	if len(p.sleeping) != 2 {
		t.Fatal("unbounded pending yields", p.sleeping)
	}
	p.Begin(Call{Coroutine: 1, Resumed: true}, 4)
	p.End(3, false)
	p.Context.Generation++
	p.Begin(Call{Coroutine: 20, Resumed: true}, 4)
	p.End(3, false)
	for _, r := range p.Snapshot(nil) {
		if r.MatchedYield || r.Suspended != 0 {
			t.Fatal("stale wait", r)
		}
	}
}

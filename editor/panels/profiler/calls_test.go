package profiler

import (
	"testing"

	"go.akarpov.ru/aego/core/trace"
)

func TestScriptCallRangeAndProfileGeneration(t *testing.T) {
	v := callView{span: 2, mode: 1}
	for i := uint64(1); i <= 4; i++ {
		v.rows = append(v.rows, trace.Call{CallContext: trace.CallContext{Frame: i, Generation: 1 + i/4, Phase: "update"}, Name: "Player.Update", Line: 4, Owner: 7, Self: 2, Total: 7})
	}
	if rows := v.visible(); len(rows) != 2 {
		t.Fatal("merged different generations", rows)
	}
	v.back = 1
	if rows := v.visible(); len(rows) != 1 || rows[0].Self != 4 || rows[0].Total != 14 || rows[0].count != 2 {
		t.Fatal(rows)
	}
	v.mode = 0
	v.filter = "#7"
	if rows := v.visible(); len(rows) != 2 || rows[0].Frame != 2 || rows[1].Frame != 3 {
		t.Fatal(rows)
	}
	v.filter = "wrong"
	if rows := v.visible(); len(rows) > 0 {
		t.Fatal(rows)
	}
}

func TestProfileFilterFromCode(t *testing.T) {
	v := callView{span: 4, file: "game.aes", line: 5}
	for i := range 5 {
		call := trace.Call{CallContext: trace.CallContext{Frame: uint64(i)}, Name: "Move", File: v.file, Line: 5}
		switch i {
		case 0:
			call.Generation = 1
		case 1:
			call.Line = 4
		case 2:
			call.Truncated = true
		}
		v.rows = append(v.rows, call)
	}
	if list := v.visible(); len(list) != 2 || list[0].Frame != 3 || list[1].Frame != 4 {
		t.Fatal(list)
	}
}

func TestSeparateSleepAndPause(t *testing.T) {
	v := callView{span: 1, mode: 1}
	a := trace.Call{Name: "Process", Resumed: true, MatchedYield: true, Suspended: 500, DebugWait: 20, Total: 10, Self: 6}
	b := a
	b.Paused = true
	c := a
	c.Host = true
	c.Suspended, c.DebugWait, c.Resumed = 0, 0, false
	v.rows = []trace.Call{a, b, c, a}
	got := v.visible()
	if len(got) != 3 || got[0].Self != 12 || got[0].waits.Suspended != 1000 || got[0].waits.DebugWait != 40 || got[0].waits.Resumes != 2 || !got[1].Paused || !got[2].Host {
		t.Fatal(got)
	}
}

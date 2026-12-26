package gameui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"go.akarpov.ru/aego/engine/schema"
)

func TestWarmHUDWork(t *testing.T) {
	var elements []string
	for i := 0; i < 199; i++ {
		elements = append(elements, fmt.Sprintf("label rect=[%d,%d,20,24] bindings=[{source=param path=hp target=text}]", i%20*20, i/20*24))
	}
	h, k, s := controls(t, controlSource(elements...))
	for _, id := range h.order {
		if id != k {
			other, _ := h.arena.Get(id)
			h.scene.SetEnabled(other.node, false)
		}
	}
	h.scene.UpdateTransforms()
	h.Measure(true)
	if err := h.SetParameter(s.reference(0), "hp", schema.Int64(46)); err != nil {
		t.Fatal(err)
	}
	frame := func() {
		h.BeginInput(h.surface)
		h.list.Reset()
		h.paint(k, s)
	}
	for range 120 {
		frame()
	}
	before := h.Profile()
	if before.Elements != 200 || before.Measures < 199 || before.Bindings < 199 || before.Sources != 1 || before.Links != 199 || before.Issues != 0 {
		t.Fatalf("invalid fixture %+v", before)
	}
	if n := testing.AllocsPerRun(300, frame); n != 0 {
		t.Fatalf("idle HUD allocated %v objects", n)
	}
	for run := 1; run <= 5; run++ {
		var elapsed [600]time.Duration
		for i := range elapsed {
			start := time.Now()
			frame()
			elapsed[i] = time.Since(start)
		}
		slices.Sort(elapsed[:])
		t.Logf("200 elements, run %d, 0 allocs, p50 %v p95 %v max %v (no GPU submission)", run, elapsed[299], elapsed[569], elapsed[599])
	}
	after := h.Profile()
	if before.Layouts != after.Layouts || before.Measures != after.Measures || before.Shapes != after.Shapes || before.Bindings != after.Bindings || before.Uploads != after.Uploads || after.Timing.Bind <= before.Timing.Bind {
		t.Fatalf("unexpected work, before %+v after %+v", before, after)
	}
	h.Measure(false)
	if h.Profile().Timing != (Timing{}) {
		t.Fatal("timers survive measurement session")
	}
}

package editor

import (
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func TestOffscreenConnectionsAndDrag(t *testing.T) {
	v := graphView{zoom: 1, selected: "b", index: map[string]int{"a": 0, "b": 1, "c": 2, "d": 3}, cards: []card{
		{id: "a", pos: mathx.V2(-800, -30), outs: []string{"b"}},
		{id: "b", pos: mathx.V2(800, -30)},
		{id: "c", pos: mathx.V2(-40, -30)},
		{id: "d", pos: mathx.V2(1000, -30), frame: "crew", outs: []string{"b"}},
	}}
	v.indexLayout()
	area := mathx.Rect{X: 80, Y: 32, W: 400, H: 300}
	check := func(nodes, links, groups []int) {
		t.Helper()
		a, b, c := v.visibleLayout(area)
		if !slices.Equal(a, nodes) || !slices.Equal(b, links) || !slices.Equal(c, groups) {
			t.Fatalf("cards %v edges %v frames %v", a, b, c)
		}
	}
	check([]int{2}, []int{4}, nil)
	v.selected = "d"
	v.dragging = true
	v.delta = mathx.V2(-1000, 0)
	check([]int{2, 3}, []int{4, 5}, []int{6})
	v.dragging = false
	v.center = mathx.V2(870, 0)
	check([]int{1, 3}, []int{4, 5}, []int{6})
	v.fold()
	check([]int{1, 3}, []int{4, 5}, []int{6})
	if n := testing.AllocsPerRun(100, func() { v.visibleLayout(area) }); n != 0 {
		t.Fatalf("panning allocated %v times", n)
	}
}

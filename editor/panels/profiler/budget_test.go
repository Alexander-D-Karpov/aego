package profiler

import (
	"testing"

	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/editor/core/context"
)

type notices struct{ n int }

func (n *notices) Notify(context.Level, string) { n.n++ }
func (n *notices) Ask(context.Question)         {}

func TestBudgetIgnoresThrottledFrames(t *testing.T) {
	for _, tc := range []struct {
		throttled bool
		want      int
	}{{false, 1}, {true, 0}} {
		n := &notices{}
		p := New(Deps{Notices: n, Throttled: func() bool { return tc.throttled }})
		f := &stats.Frame{FrameTime: 1.0 / 15}
		for i := range 3 {
			p.budget(10+float64(i), f)
		}
		if n.n != tc.want {
			t.Fatalf("throttled=%v: %d notices, want %d", tc.throttled, n.n, tc.want)
		}
	}
}

func TestRepeatedSlowBurstsLeaveStatusBarAvailable(t *testing.T) {
	n := &notices{}
	p := New(Deps{Notices: n})
	for _, tc := range []struct {
		at   float64
		want int
	}{{1, 0}, {5, 1}, {10.1, 1}, {13.1, 1}, {15.1, 2}} {
		p.budget(tc.at-0.1, &stats.Frame{FrameTime: 1.0 / 60})
		for i := range 3 {
			p.budget(tc.at+float64(i)/15, &stats.Frame{FrameTime: 1.0 / 15})
		}
		if n.n != tc.want {
			t.Fatalf("burst at %.1fs: %d notices, want %d", tc.at, n.n, tc.want)
		}
	}
}

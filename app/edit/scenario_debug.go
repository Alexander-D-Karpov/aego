package edit

import (
	"context"
	"iter"
	"time"
)

type debugTest struct {
	next func() (bool, bool)
	stop func()
}

func (s *Session) startDebugTest(ctx context.Context, run func(func() bool)) {
	h := s.Scripts
	h.scenario = true
	h.startDebug()
	next, stop := iter.Pull(func(yield func(bool) bool) {
		defer func() {
			h.scenario = false
			h.debug.Index(h.prog.ID, h.prog.Ordered())
		}()
		run(func() bool { return ctx.Err() == nil && yield(true) && ctx.Err() == nil })
	})
	s.debugTest = &debugTest{next, stop}
	s.tickDebugTest()
}

func (s *Session) tickDebugTest() {
	task := s.debugTest
	if task == nil || s.Scripts.debug.Waiting() {
		return
	}
	start := time.Now()
	for i := 0; i < 16; i++ {
		if _, ok := task.next(); !ok {
			s.debugTest = nil
			return
		}
		if s.Scripts.debug.Waiting() || time.Since(start) >= 4*time.Millisecond {
			return
		}
	}
}

func (s *Session) stopDebugTest() {
	if s.cancelTests != nil {
		s.cancelTests()
	}
	if t := s.debugTest; t != nil {
		s.debugTest = nil
		t.stop()
	}
}

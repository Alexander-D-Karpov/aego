package debugger

import (
	"fmt"

	"go.akarpov.ru/aego/script/vm"
)

const (
	StepReturned = "script call returned"
	StepOrphaned = "coroutine ended or owner removed"
)

func (s *Session) CancelStep() {
	s.follow = vm.CoHandle{}
	s.wait = vm.WaitInfo{}
	s.suspended = nil
	s.step = Continue
	s.target = Position{}
	s.root, s.call = 0, 0
}

func (s *Session) endStep(reason string) {
	s.CancelStep()
	if s.OnStepEnd != nil {
		s.OnStepEnd(reason)
	}
}

// Suspended returns detached locals for the pending coroutine, never a live synchronous frame.
func (s *Session) Suspended() *Frame { return s.suspended }

func (s *Session) Following() bool { return !s.follow.IsZero() }

func (s *Session) CanCancelStep() bool { return s.Following() || s.step == ToCursor }

func (s *Session) PendingStep() string {
	if s.step == ToCursor {
		return fmt.Sprintf("%s:%d", s.target.File, s.target.Line)
	}
	if !s.Following() {
		return ""
	}
	label := fmt.Sprintf("#%d.%d", s.follow.Index, s.follow.Gen)
	w := s.wait
	switch w.Kind {
	case vm.WaitFrames:
		return fmt.Sprintf("%s · frames(%d)", label, w.Ticks)
	case vm.WaitFixed:
		return fmt.Sprintf("%s · fixed(%d)", label, w.Ticks)
	case vm.WaitTime:
		return fmt.Sprintf("%s · wait(%.3f)", label, w.Seconds)
	case vm.WaitUnscaled:
		return fmt.Sprintf("%s · waitUnscaled(%.3f)", label, w.Seconds)
	case vm.WaitAwait:
		return fmt.Sprintf("%s · await #%d.%d", label, w.Target.Index, w.Target.Gen)
	case vm.WaitHandle:
		return fmt.Sprintf("%s · await %d/%d", label, w.ExternalType, w.ExternalID)
	}
	return label
}

func (s *Session) reachesStep(m *vm.Machine) bool {
	if s.step == ToCursor {
		return false
	}
	if s.Following() {
		depth := m.CoroutineDepth(s.follow)
		if depth == 0 {
			return false
		}
		return s.step == Into || depth == m.Depth()
	}
	if s.step != Continue && s.root != 0 && s.root != m.CallID(1) {
		s.endStep(StepReturned)
		return false
	}
	switch s.step {
	case Into:
		return true
	case Over:
		return m.Depth() < s.depth || m.Depth() == s.depth && m.CallID(s.depth) == s.call
	case Out:
		return m.Depth() < s.depth
	}
	return false
}

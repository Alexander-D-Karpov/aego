package coroutine

import "go.akarpov.ru/aego/script/vm"

// WaitingFor reads the same clock and deadline as the scheduler without advancing it.
func (s *Scheduler) WaitingFor(h vm.CoHandle) (vm.WaitInfo, bool) {
	r := s.get(h)
	if r == nil {
		return vm.WaitInfo{}, false
	}
	switch r.where {
	case inFrames:
		return vm.WaitInfo{Kind: vm.WaitFrames, Ticks: max(s.frame, r.frame) - s.frame}, true
	case inFixed:
		return vm.WaitInfo{Kind: vm.WaitFixed, Ticks: max(s.fixedN, r.frame) - s.fixedN}, true
	case inTimed:
		return vm.WaitInfo{Kind: vm.WaitTime, Seconds: max(0, r.key-s.now)}, true
	case inUnscaled:
		return vm.WaitInfo{Kind: vm.WaitUnscaled, Seconds: max(0, r.key-s.real)}, true
	case inAwait:
		return vm.WaitInfo{Kind: vm.WaitAwait, Target: r.target}, true
	case inHandle:
		return vm.WaitInfo{Kind: vm.WaitHandle, ExternalType: r.htyp, ExternalID: r.hid}, true
	}
	return vm.WaitInfo{}, false
}

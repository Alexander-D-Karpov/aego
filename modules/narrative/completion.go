package narrative

import (
	"go.akarpov.ru/aego/contracts/scriptwait"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/script/abi"
)

type completion uint64

var typeCompletion = abi.HandleID(ScriptModule + ".Completion")

func (s *Service) awaiting(key uint64) bool {
	for i := range s.sessions {
		x := &s.sessions[i]
		if x.completion == key && key != 0 {
			return x.run != nil && !x.run.Done() && s.sc.IsAlive(x.owner)
		}
	}
	return false
}

func (s *Service) complete(x *session) {
	key := x.completion
	if key == 0 {
		return
	}
	x.completion = 0
	if w, ok := engine.ServiceOf[scriptwait.Waker](s.world, scriptwait.ServiceID); ok {
		w.Complete(typeCompletion, key)
	}
}

func (s *Service) completeAll() {
	for i := range s.sessions {
		s.complete(&s.sessions[i])
	}
}

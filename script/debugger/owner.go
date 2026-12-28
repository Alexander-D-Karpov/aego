// Package debugger drives script stops on the simulation owner's thread.
package debugger

import (
	"iter"
	"time"

	"go.akarpov.ru/aego/script/vm"
)

type owner struct {
	next  func() (bool, bool)
	stop  func()
	yield func(bool) bool
	wait  time.Duration
}

// run and resume must execute with the same OS thread locking policy as the editor.
func (o *owner) run(m *vm.Machine, probe vm.Probe, tick func()) {
	o.wait = 0
	o.next, o.stop = iter.Pull(func(yield func(bool) bool) {
		defer func() {
			m.Probe = nil
			o.yield = nil
			if p := recover(); p != nil && !vm.IsCancellation(p) {
				panic(p)
			}
		}()
		o.yield = yield
		m.Probe = probe
		tick()
	})
	o.resume()
}

func (o *owner) pause(m *vm.Machine) {
	if m.Profile != nil {
		m.Profile.Pause()
		defer m.Profile.Resume()
	}
	start := time.Now()
	if !o.yield(true) {
		m.CancelExecution()
	}
	wait := time.Since(start)
	o.wait += wait
	m.DebugWait += wait
}

func (o *owner) resume() {
	done := true
	defer func() {
		if done {
			o.next, o.stop = nil, nil
		}
	}()
	_, ok := o.next()
	done = !ok
}

func (o *owner) cancel() {
	if stop := o.stop; stop != nil {
		o.next, o.stop = nil, nil
		stop()
	}
}

package engine

import (
	"errors"
	"fmt"
	"strings"
)

const maxExternalCalls = 1024
const maxExternalName = 192

// ExternalResult is a logical reply. It contains no callback, addresses or transport payload.
type ExternalResult struct {
	Key    string
	Tick   uint64
	Value  int64
	Failed bool
}

type externalFrame struct {
	active bool
	events []ExternalResult
	index  int
	err    error
	nested bool
}

// BeginExternals binds one frame of ordered inputs to the simulation thread.
func (w *World) BeginExternals(events []ExternalResult) {
	w.external = externalFrame{active: true}
	if w.Replaying() {
		w.external.events = events
	}
}

func (w *World) EndExternals() ([]ExternalResult, error) {
	f := w.external
	w.external = externalFrame{}
	if f.err == nil && w.Replaying() && f.index != len(f.events) {
		return nil, fmt.Errorf("replay missed external result %d of %d", f.index+1, len(f.events))
	}
	return f.events, f.err
}

// External samples a completed external operation once. Apply its logical result outside live.
func (w *World) External(key string, live func() (int64, error)) (int64, error) {
	if len(key) == 0 || len(key) > maxExternalName || live == nil {
		return 0, errors.New("expected an external call with a key of 1 to 192 bytes")
	}
	if w == nil {
		return live()
	}
	f := &w.external
	if f.nested {
		f.err = errors.New("cannot nest recorded external calls")
		return 0, f.err
	}
	if f.err != nil {
		if !w.Replaying() {
			return live()
		}
		return 0, f.err
	}
	if !f.active {
		if w.Replaying() {
			return 0, errors.New("no recorded external result outside replay frame")
		}
		return live()
	}
	tick := w.Time.Tick()
	if w.Replaying() {
		if f.index >= len(f.events) || f.events[f.index].Key != key || f.events[f.index].Tick != tick {
			f.err = fmt.Errorf("external result mismatch at tick %d, call %d", tick, f.index+1)
			return 0, f.err
		}
		e := f.events[f.index]
		f.index++
		if e.Failed {
			return e.Value, errors.New("recorded external operation failed")
		}
		return e.Value, nil
	}
	if len(f.events) >= maxExternalCalls {
		f.err = errors.New("too many external results in one frame")
		// Reaching a recording limit must not suppress live game actions.
		return live()
	}
	f.nested = true
	value, err := live()
	f.nested = false
	f.events = append(f.events, ExternalResult{Key: strings.Clone(key), Tick: tick, Value: value, Failed: err != nil})
	return value, err
}

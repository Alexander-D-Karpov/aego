//go:build aego_editor

package docsview

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/platform/input"
)

// ControlState lets the native/browser contract harness replay bounded input at fixed frame boundaries.
type ControlState struct {
	Enabled       bool `json:"enabled"`
	Remaining     int  `json:"remaining"`
	keys          []input.Scancode
	held          []input.Scancode
	started       bool
	waiting       bool
	framesPerDraw int
}

const maxControlFrames = 600

func controlKey(name string) (input.Scancode, bool) {
	if len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z' {
		return input.KeyA + input.Scancode(name[0]-'A'), true
	}
	switch name {
	case "Escape":
		return input.KeyEscape, true
	case "Tab":
		return input.KeyTab, true
	case "Enter":
		return input.KeyEnter, true
	case "Space":
		return input.KeySpace, true
	case "Left":
		return input.KeyLeft, true
	case "Right":
		return input.KeyRight, true
	case "Up":
		return input.KeyUp, true
	case "Down":
		return input.KeyDown, true
	}
	return input.KeyUnknown, false
}

func (a *App) releaseControlKeys() {
	for _, key := range a.control.held {
		a.e.Input().ApplyKeyUp(key, 0, 0)
	}
	a.control.held = nil
	a.control.keys = nil
	a.control.started = false
}

func (a *App) cancelControlAdvance() {
	a.control.Remaining = 0
	a.releaseControlKeys()
}

func (a *App) setControl(on bool, framesPerDraw int) error {
	if a.control.Remaining != 0 {
		return fmt.Errorf("a controlled input sequence is still running")
	}
	if framesPerDraw < 0 || framesPerDraw > 8 {
		return fmt.Errorf("controlled presentation accepts at most eight frames per draw")
	}
	a.releaseControlKeys()
	a.control.framesPerDraw = max(1, framesPerDraw)
	a.control.Enabled = on
	return nil
}

func (a *App) advanceControl(frames int, names []string) error {
	if !a.control.Enabled || a.control.Remaining != 0 {
		return fmt.Errorf("frame control is disabled or busy")
	}
	if frames < 1 || frames > maxControlFrames || len(names) > 8 {
		return fmt.Errorf("controlled input exceeds its frame or key budget")
	}
	keys := make([]input.Scancode, 0, len(names))
	seen := make(map[input.Scancode]bool, len(names))
	for _, name := range names {
		key, ok := controlKey(strings.TrimSpace(name))
		if !ok || seen[key] {
			return fmt.Errorf("unknown or duplicate gameplay key %q", name)
		}
		seen[key] = true
		keys = append(keys, key)
	}
	if st := a.session.State(); !st.Running || st.Held {
		return fmt.Errorf("the Try world must be playing before advancing it")
	}
	a.control.started = false
	a.control.keys, a.control.Remaining = keys, frames
	return nil
}

func (a *App) streamingBarrier() bool {
	w := a.session.Controller().World()
	return w != nil && w.Time != nil && w.Time.Barrier()
}

func (a *App) tickSession(dt float64) {
	a.control.waiting = false
	if !a.control.Enabled {
		a.session.Tick(dt)
		return
	}
	if a.control.Remaining == 0 {
		return
	}
	// A preparation barrier advances the loader but must not spend the next scripted input frame.
	if a.streamingBarrier() {
		a.control.waiting = true
		a.session.Tick(0)
		return
	}
	if len(a.control.keys) > 0 || len(a.control.held) > 0 {
		a.session.Controller().SetCapture(true, mathx.Vec2{}, mathx.V2(float32(a.opt.Width), float32(a.opt.Height)))
	}
	if !a.control.started {
		// Deliver release edges inside the next simulated frame, after host input polling.
		for _, key := range a.control.held {
			if !slices.Contains(a.control.keys, key) {
				a.e.Input().ApplyKeyUp(key, 0, 0)
			}
		}
		for _, key := range a.control.keys {
			if !slices.Contains(a.control.held, key) {
				a.e.Input().ApplyKeyDown(key, 0, 0, false)
			}
		}
		a.control.held = a.control.keys
		a.control.started = true
	}
	n := min(max(1, a.control.framesPerDraw), a.control.Remaining)
	started := time.Now()
	a.session.Tick(1.0 / 60.0)
	a.control.Remaining--
	if n == 1 {
		return
	}
	// One host presentation may advance several game frames.
	in := a.e.Input()
	first := *in
	for i := 1; i < n && !a.streamingBarrier() && time.Since(started) < 8*time.Millisecond; i++ {
		in.BeginFrame()
		a.session.Tick(1.0 / 60.0)
		a.control.Remaining--
	}
	*in = first
}

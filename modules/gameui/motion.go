package gameui

import (
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/curve"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/uidoc"
)

type motion struct {
	token                              clock.PauseToken
	player                             int
	active, closing                    bool
	progress, start, elapsed, duration float32
	hover                              *feedback
}

type feedback struct {
	tint, source, destination  mathx.Color
	press, from, goal, elapsed float32
}

func (h *Host) SetReducedMotion(reduce bool) { h.reduced = reduce }

func (h *Host) lockModal(w *widget, pause bool) bool {
	if !pause || h.restoring != nil {
		return true
	}
	if h.world == nil || h.world.Time == nil {
		return false
	}
	w.token = h.world.Time.AcquirePause()
	return w.token != 0
}

func (h *Host) unlockModal(w *widget) {
	if w.token != 0 && h.world != nil && h.world.Time != nil {
		h.world.Time.ReleasePause(w.token)
		w.token = 0
	}
}

func (h *Host) releaseModals(s *screen) {
	for _, i := range s.modals {
		w := &s.state[i]
		if w.active {
			w.active = false
			h.interrupted++
			h.notify(s.at(h.roots[s.node], i), w.player, TransitionCancel)
		}
		h.unlockModal(w)
	}
}

// transition starts at the last presented value, including on direction changes.
func (h *Host) transition(s *screen, i, player int, show bool) bool {
	m := &s.state[i].motion
	if m.active {
		h.interrupted++
		m.active = false
		h.notify(s.at(h.roots[s.node], i), m.player, TransitionCancel)
	} else if show {
		m.progress = 0
	} else {
		m.progress = 1
	}
	m.closing = !show
	m.player = player
	m.start = m.progress
	m.elapsed = 0
	m.duration = s.template.Items[i].Style(0, nil).Duration
	m.active = !h.reduced && m.duration > 0
	if !m.active {
		m.progress = 0
		if show {
			m.progress = 1
		}
		h.finished++
		h.notify(s.at(h.roots[s.node], i), player, TransitionEnd)
	}
	return m.active
}

type presentationSystem struct{}

func (presentationSystem) Run(c *engine.Context) {
	if h := Of(c.World); h != nil {
		h.present(float32(c.Unscaled), float32(c.Dt))
	}
}

func (h *Host) present(real, game float32) {
	h.advanceCaptions(real, game)
	real = min(.1, max(0, real))
	for n := 0; n < len(h.order); n++ {
		key := h.order[n]
		s, _ := h.arena.Get(key)
		h.flushModel(s)
		if s.scale <= 0 {
			continue
		}
		for _, i := range s.animated {
			item := &s.template.Items[i]
			m := &s.state[i].motion
			dt := real
			if item.Element.Control.GameTime {
				dt = max(0, game)
			}
			if m.active {
				m.elapsed += dt
				u := min(1, m.elapsed/m.duration)
				if h.reduced {
					u = 1
				}
				end := float32(1)
				if m.closing {
					end = 0
				}
				m.progress = m.start + (end-m.start)*curve.Ease(curve.OutCubic, u)
				if u >= 1 {
					m.active = false
					h.finished++
					h.notify(s.at(key, i), m.player, TransitionEnd)
					if m.closing {
						h.finishDismiss(s.at(key, i), m.player)
					}
				}
			}
			if !item.Element.Control.Focusable {
				continue
			}
			state := h.state(key, s, i)
			style := item.Style(state, nil)
			if m.hover == nil {
				base := item.Style(0, nil).Fill
				m.hover = &feedback{tint: base, source: base, destination: base}
			}
			f := m.hover
			goal := float32(0)
			if state&uidoc.Pressed != 0 && !h.reduced {
				goal = 1
			}
			if style.Fill != f.destination || f.goal != goal {
				f.source, f.destination = f.tint, style.Fill
				f.from, f.goal = f.press, goal
				f.elapsed = 0
			}
			f.elapsed += dt
			u := float32(1)
			if !h.reduced && style.Duration > 0 {
				u = curve.Ease(curve.OutQuad, min(1, f.elapsed/style.Duration))
			}
			f.press = f.from + (f.goal-f.from)*u
			f.tint = f.source.Lerp(f.destination, u)
		}
	}
	h.sortScreens()
	h.layout(h.surface.Width, h.surface.Height)
	h.speakFocus()
}

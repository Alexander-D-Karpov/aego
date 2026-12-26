package gameui

import (
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/uidoc"
	raw "go.akarpov.ru/aego/platform/input"
)

func (h *Host) outputArea(player, width, height int) mathx.Rect {
	if h.session != nil {
		return h.session.Output(player, width, height)
	}
	out := mathx.Rect{W: float32(width), H: float32(height)}
	if uint(player) < uint(len(h.outputs)) && h.outputs[player].W > 0 {
		return uidoc.Fraction(out, h.outputs[player])
	}
	return out
}

func (h *Host) acceptOwner(player int, s *screen) bool {
	if s.root.Player >= 0 {
		return int(s.root.Player) == player
	}
	return h.session == nil || s.modal() < 0 || player == h.session.SessionOwner()
}

func (h *Host) pointerFor(player int, keyboard bool, in *raw.State) bool {
	_, touch, cancelled := in.Pointer()
	p := &h.inputs[player]
	if p.pointerOwned && (cancelled || p.touch) {
		return true
	}
	if !touch {
		return keyboard
	}
	if !in.ButtonPressed(raw.MouseLeft) {
		return false
	}
	if h.session == nil {
		return keyboard
	}
	pos := in.PressPos()
	u := h.surface
	if u.LogicalW > 0 && u.LogicalH > 0 {
		pos.X *= float32(u.Width) / float32(u.LogicalW)
		pos.Y *= float32(u.Height) / float32(u.LogicalH)
	} else {
		pos = pos.Scale(max(1, u.Density))
	}
	if m, ok := h.resolve(h.modal(player)); ok && m.root.Player < 0 {
		return player == h.session.SessionOwner()
	}
	for seat := range h.session.Players() {
		r := h.outputArea(seat, u.Width, u.Height)
		if pos.X < r.X || pos.Y < r.Y || pos.X >= r.X+r.W || pos.Y >= r.Y+r.H {
			continue
		}
		// Shared controls follow the session owner even over a disconnected player's reserved viewport.
		hit := h.hit(seat, in.PressPos())
		if s, ok := h.resolve(hit); ok && s.root.Player < 0 {
			return player == h.session.SessionOwner() && h.hit(player, in.PressPos()) == hit
		}
		return player == seat
	}
	return false
}

func (h *Host) SeatChanged(player int, seat localplay.Seat, owner int) {
	if uint(player) >= uint(len(h.inputs)) {
		return
	}
	if !seat.Connected() {
		p := &h.inputs[player]
		h.cancelGesture(player)
		h.stopEdit(p.focus, false)
		h.fold(player)
		*p = playerState{}
		if h.preferences != nil && h.preferences.player == player {
			h.ClosePreferences()
		}
		for _, key := range h.order {
			s, ok := h.arena.Get(key)
			if !ok || s.template == nil {
				continue
			}
			for s.modal() >= 0 {
				i := s.modal()
				if int(s.root.Player) != player && (s.root.Player >= 0 || s.state[i].player != player) {
					break
				}
				if s.scale <= 0 {
					h.releaseModals(s)
					s.modals = nil
					break
				}
				h.finishDismiss(s.at(key, i), player)
				if s.modal() == i {
					break
				}
			}
			if int(s.root.Player) == player {
				h.cancel(key)
			}
		}
	}
	h.layout(h.surface.Width, h.surface.Height)
}
func (p *preferences) disabled(h *Host, k settings.Key) string {
	if _, local := p.controls[k]; !local && h.session != nil && p.player != h.session.SessionOwner() && (p.personal == nil || p.personal.PreferenceSeat(k) != p.player) {
		return i18n.T("settings.owner_only", "Only the session owner can change shared settings.").In(p.lang)
	}
	return h.settings.DisabledReason(k, p.lang)
}

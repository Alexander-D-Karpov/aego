package audio

import (
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
)

type listeners struct {
	mode           string
	primary        int
	points         [localplay.MaxSeats]mathx.Vec2
	active         uint8
	enabled, joint bool
}

func (s *Service) session() localplay.Session {
	if s.world == nil {
		return nil
	}
	a, _ := engine.ServiceOf[localplay.Session](s.world, localplay.ServiceID)
	return a
}
func (s *Service) ListenLocal(mode string, player int) bool {
	a := s.session()
	if a == nil || player < -1 || player >= a.Players() || mode != "auto" && mode != "joint" && mode != "primary" {
		return false
	}
	s.local.mode, s.local.primary = mode, player
	return true
}
func (s *Service) prepareListeners() bool {
	a := s.session()
	l := &s.local
	l.active = 0
	l.enabled = a != nil
	if !l.enabled {
		return false
	}
	l.joint = l.mode == "joint" || (l.mode == "" || l.mode == "auto") && a.Layout() != "shared"
	selected := l.primary
	if l.mode == "" || selected < 0 {
		selected = a.SessionOwner()
	}
	s.listenerNode = scene.NodeHandle{}
	s.listen = mathx.Vec2{}
	for p := range a.Players() {
		seat := a.Seat(p)
		if !seat.Connected() || seat.Actor.IsZero() {
			continue
		}
		node := s.scene.Handle(seat.Actor)
		if node.IsZero() || !s.scene.EffectiveEnabled(node) {
			continue
		}
		pos := translation(s.scene.RenderWorld(node))
		l.points[p] = pos
		if l.active == 0 || selected == p {
			s.listenerNode = node
			s.listen = pos
		}
		l.active |= 1 << p
	}
	return true
}
func (s *Service) spatialAt(sp Spatial, pos mathx.Vec2) (gain, pan float32) {
	l := &s.local
	if !l.enabled {
		return sp.At(s.listen, pos)
	}
	if l.active == 0 {
		return 0, 0
	}
	if !l.joint {
		return sp.At(s.listen, pos)
	}
	for i, point := range l.points {
		if l.active&(1<<i) == 0 {
			continue
		}
		if g, p := sp.At(point, pos); g > gain {
			gain, pan = g, p
		}
	}
	return gain, pan
}
func (s *Service) cueGain(player int) float32 {
	a := s.session()
	if a == nil {
		if player == 0 {
			return 1
		}
		return 0
	}
	if !a.Seat(player).Connected() {
		return 0
	}
	if prefs, ok := a.(interface{ CueGain(int) float32 }); ok {
		return prefs.CueGain(player)
	}
	return 1
}
func (s *Service) PlayFor(clip ids.AssetID, player int, owner scene.NodeHandle) Sound {
	if s.cueGain(player) <= 0 {
		return 0
	}
	r := s.request(clip, Options{Unscaled: true, Bus: BusUI}, owner)
	r.personal = player + 1
	return s.start(&r)
}

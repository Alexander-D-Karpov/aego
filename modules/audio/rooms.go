package audio

import (
	"math/bits"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
)

func zoneTime(specific, fallback float32) float32 {
	if specific > 0 {
		return min(60, specific)
	}
	return fallback
}

func (s *Service) zoneWeight(h scene.NodeHandle, z *AudioZone2D) float32 {
	a := z.Area
	if a.W <= 0 || a.H <= 0 || !s.scene.EffectiveEnabled(h) {
		return 0
	}
	ear := s.listen
	if z.Listener != 0 {
		i := z.Listener - 1
		if i < 0 || i >= int32(len(s.local.points)) || s.local.active&(1<<i) == 0 {
			return 0
		}
		ear = s.local.points[i]
	}
	inv, ok := s.scene.RenderWorld(h).Inverse()
	if !ok {
		return 0
	}
	return z.WeightAt(inv.Apply(ear))
}

// WeightAt evaluates the listener in the zone's local coordinates.
func (z *AudioZone2D) WeightAt(p mathx.Vec2) float32 {
	a := z.Area
	if a.W <= 0 || a.H <= 0 {
		return 0
	}
	if !(p.X >= a.X && p.X <= a.X+a.W && p.Y >= a.Y && p.Y <= a.Y+a.H) {
		return 0
	}
	if z.EdgeWidth <= 0 {
		return 1
	}
	d := min(p.X-a.X, a.X+a.W-p.X, p.Y-a.Y, a.Y+a.H-p.Y)
	t := mathx.Clamp(d/z.EdgeWidth, 0, 1)
	return t * t * (3 - 2*t)
}

type roomControl struct {
	from, to   int
	gain, fade float32
}

func (m *Module) sendRoom(k, from, to int, gain, fade float32) {
	m.pendingRoom[k] = roomControl{from, to, gain, fade}
	pendingBus(&m.dirtyRoom, k, m.mixer.SetSend(from, to, gain, fade))
}
func (m *Module) retryRooms() {
	for mask := m.dirtyRoom; mask != 0; mask &= mask - 1 {
		i := bits.TrailingZeros64(mask)
		c := m.pendingRoom[i]
		m.sendRoom(i, c.from, c.to, c.gain, c.fade)
	}
}

func (s *Service) applyRoom(b int, best *AudioZone2D, winner *zoneState) {
	if b >= len(s.m.routes) {
		return
	}
	for j, send := range s.m.routes[b].Sends {
		if send.Room.Wet == 0 {
			continue
		}
		to, ok := s.m.mixer.Bus(send.To)
		if !ok {
			continue
		}
		k := s.m.roomBase[b] + j
		bit := uint64(1) << k
		active := s.roomActive&bit != 0
		value := send.Gain
		if best != nil && best.Room == send.To && best.Send >= 0 && best.Send <= 1 {
			value += (best.Send - value) * winner.weight
			if active && s.roomTargets[k] == value {
				continue
			}
			s.roomActive |= bit
		} else {
			if !active {
				continue
			}
			s.roomActive &^= bit
		}
		s.roomTargets[k] = value
		s.m.sendRoom(k, b, to, value, min(60, max(0, s.fades[b])))
	}
}

func (s *Service) restoreRooms() {
	if s.mixer() == nil || s.roomActive == 0 {
		return
	}
	for i := range s.fades {
		s.fades[i] = OwnerFade
		s.applyRoom(i, nil, nil)
	}
}

type ZoneInfo struct {
	Weight, Send, Fade, Exit float32
	Winner                   bool
	Competing                int
}

func (s *Service) Zone(h scene.NodeHandle) ZoneInfo {
	for i := range s.zones {
		z := &s.zones[i]
		if z.node != h {
			continue
		}
		v := ZoneInfo{Weight: z.weight, Winner: z.winner, Competing: z.competing}
		if !z.winner {
			return v
		}
		c, ok := scene.Get[AudioZone2D](s.scene, h)
		if ok && int(c.Bus) < busCount {
			v.Fade, v.Exit = s.fades[c.Bus], s.exits[c.Bus]
			if int(c.Bus) < len(s.m.routes) {
				for j, r := range s.m.routes[c.Bus].Sends {
					k := s.m.roomBase[c.Bus] + j
					if r.To == c.Room && s.roomActive&(1<<k) != 0 {
						v.Send = s.roomTargets[k]
					}
				}
			}
		}
		return v
	}
	return ZoneInfo{}
}

package scene

import "go.akarpov.ru/aego/core/mathx"

type presEntry struct {
	owner NodeHandle
	local Transform2D
}

func (s *Scene) SetPresentationLocal(h NodeHandle, t Transform2D) {
	n, ok := s.node(h)
	if !ok || n.space != Space2D {
		return
	}
	if n.pres > 0 {
		s.pres[n.pres-1].local = t
	} else {
		s.pres = append(s.pres, presEntry{owner: h, local: t})
		n.pres = int32(len(s.pres))
	}
	s.presDirty = true
}

func (s *Scene) PresentationLocal(h NodeHandle) (Transform2D, bool) {
	n, ok := s.nodes.Get(h)
	if !ok || n.pres == 0 {
		return Transform2D{}, false
	}
	return s.pres[n.pres-1].local, true
}

func (s *Scene) DropPresentationLocal(h NodeHandle) {
	n, ok := s.nodes.Get(h)
	if !ok || n.pres == 0 {
		return
	}
	i, last := int(n.pres-1), len(s.pres)-1
	if i != last {
		s.pres[i] = s.pres[last]
		if m, ok := s.nodes.Get(s.pres[i].owner); ok && m.pres == int32(last+1) {
			m.pres = int32(i + 1)
		}
	}
	s.pres = s.pres[:last]
	n.pres = 0
	s.presDirty = true
}

func (s *Scene) ClearPresentation() {
	s.ClearRenderLayer()
	if len(s.pres) == 0 {
		return
	}
	for i := range s.pres {
		if n, ok := s.nodes.Get(s.pres[i].owner); ok && n.pres == int32(i+1) {
			n.pres = 0
		}
	}
	s.pres = s.pres[:0]
	s.presDirty = true
}

func (s *Scene) HasPresentation() bool {
	return len(s.pres) > 0 || len(s.overlay) != 0
}

func (s *Scene) RenderWorld(h NodeHandle) mathx.Mat3 {
	n, ok := s.nodes.Get(h)
	if !ok {
		return mathx.Mat3Identity()
	}
	switch {
	case s.moved(n) || s.presDirty:
		s.UpdateTransforms()
	case s.renderStale:
		s.updateRender()
	case n.has(flagWorldDirty):
		s.resolveWorld(h, n)
	}
	if n.rslot > 0 {
		return s.render[n.rslot-1]
	}
	return n.world
}

// updateRender computes the presentation poses a read in place of a full update left out. Nodes moved since then stay as they are.
func (s *Scene) updateRender() {
	s.render = s.render[:0]
	for _, h := range s.preOrder {
		n, ok := s.nodes.Get(h)
		if !ok || !n.has(flagAlive) || s.moved(n) {
			continue
		}
		if n.has(flagWorldDirty) {
			s.resolveWorld(h, n)
		}
		if p, ok := s.nodes.Get(n.parent); ok {
			s.renderOf(h, n, p, p.space == Space3D)
		}
	}
	s.renderStale = false
}

func (s *Scene) renderOf(h NodeHandle, n, p *nodeData, parent3 bool) {
	var pose Transform2D
	var over bool
	if len(s.overlay) > 0 {
		pose, over = s.overlay[h]
	}
	if n.space != Space2D || (!over && n.pres == 0 && p.rslot == 0) {
		n.rslot = 0
		return
	}
	local := n.local
	if over {
		local = pose
	} else if n.pres > 0 {
		local = s.pres[n.pres-1].local
	}
	m := local.Matrix()
	if !parent3 {
		base := p.world
		if p.rslot > 0 {
			base = s.render[p.rslot-1]
		}
		m = base.Mul(m)
	}
	s.render = append(s.render, m)
	n.rslot = int32(len(s.render))
}

// SetRenderLocal layers a frame pose over simulation, interpolation and animation. It is rebuilt after a restore.
func (s *Scene) SetRenderLocal(h NodeHandle, t Transform2D) {
	if n, ok := s.node(h); !ok || n.space != Space2D || h == s.root {
		return
	}
	if s.overlay == nil {
		s.overlay = map[NodeHandle]Transform2D{}
	}
	s.overlay[h] = t
	s.presDirty = true
}

// ClearRenderLayer exposes the current underlying pose, including changes made while it was covered.
func (s *Scene) ClearRenderLayer() {
	if len(s.overlay) > 0 {
		clear(s.overlay)
		s.presDirty = true
	}
}

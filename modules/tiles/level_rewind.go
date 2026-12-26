package tiles

import (
	"maps"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/engine"
)

type levelManagerSnapshot struct {
	fadeUntil        float64
	pendingPortal    *Portal2D
	pendingPlacement ids.NodeID
	portalCooldown   int
	arrivalSpawn     string
	active           map[ids.NodeID]*ActiveLevelInstance
	visited          map[ids.NodeID]*VisitedLevelDiff
	regions          map[ids.NodeID]*streamRegion
	placements       map[ids.NodeID]*streamRegion
	pending          map[ids.NodeID]*asyncPrepJob
	barrier          bool
}

func (s *levelManagerSnapshot) Size() int {
	n := 128 + len(s.arrivalSpawn) + (len(s.regions)+len(s.placements))*128
	if p := s.pendingPortal; p != nil {
		n += 64 + len(p.TargetInstance) + len(p.TargetSpawn) + len(p.Transition)
	}
	for _, a := range s.active {
		n += 128 + 48*len(a.AuthoredNodes)
	}
	for _, d := range s.visited {
		n += 160 + len(d.objectState) + 16*len(d.DestroyedNodes) + 56*len(d.NodeTransforms) + 32*len(d.NodeEnabled)
		for _, t := range d.terrain {
			n += 48 + len(t.intGrid) + len(t.locked) + len(t.recipe) + len(t.noiseOwned)
		}
		for _, v := range d.TileChunks {
			n += 48 + len(v)
		}
	}
	for _, j := range s.pending {
		n += 160 + len(j.rawBytes)
	}
	return n
}

func cloneActive(src map[ids.NodeID]*ActiveLevelInstance) map[ids.NodeID]*ActiveLevelInstance {
	out := make(map[ids.NodeID]*ActiveLevelInstance, len(src))
	for id, a := range src {
		cp := *a
		cp.AuthoredNodes = maps.Clone(a.AuthoredNodes)
		out[id] = &cp
	}
	return out
}

func cloneVisited(src map[ids.NodeID]*VisitedLevelDiff) map[ids.NodeID]*VisitedLevelDiff {
	out := make(map[ids.NodeID]*VisitedLevelDiff, len(src))
	for id, d := range src {
		cp := *d
		cp.DestroyedNodes = slices.Clone(d.DestroyedNodes)
		cp.NodeTransforms = maps.Clone(d.NodeTransforms)
		cp.NodeEnabled = maps.Clone(d.NodeEnabled)
		cp.TileChunks = maps.Clone(d.TileChunks)
		cp.terrain = maps.Clone(d.terrain)
		out[id] = &cp
	}
	return out
}

func (m *LevelManager) Capture(reuse rewind.Key) rewind.Key {
	s, ok := reuse.(*levelManagerSnapshot)
	if !ok {
		s = &levelManagerSnapshot{}
	}
	s.pendingPlacement = m.pendingPlacement
	s.fadeUntil = m.fadeUntil
	s.pendingPortal = m.pendingPortal // Immutable copy of the touched portal.
	s.portalCooldown, s.arrivalSpawn = m.portalCooldown, m.arrivalSpawn
	s.active = cloneActive(m.active)
	s.visited = cloneVisited(m.visited)
	// Region descriptors and delivered byte slices are immutable.
	s.regions = maps.Clone(m.regions)
	s.placements = maps.Clone(m.placements)
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	s.barrier = m.barrierHeld
	s.pending = make(map[ids.NodeID]*asyncPrepJob, len(m.pending))
	for id, j := range m.pending {
		cp := *j
		cp.cancel = nil
		cp.prepared = nil // Keep only the immutable input in a keyframe.
		s.pending[id] = &cp
	}
	return s
}

func (m *LevelManager) Restore(k rewind.Key) {
	s, ok := k.(*levelManagerSnapshot)
	if !ok {
		return
	}
	m.portalRequest++
	m.portalQueued = false
	m.pendingPlacement = s.pendingPlacement
	m.fadeUntil = s.fadeUntil
	m.pendingPortal = s.pendingPortal
	m.portalCooldown, m.arrivalSpawn = s.portalCooldown, s.arrivalSpawn
	m.active = cloneActive(s.active)
	m.visited = cloneVisited(s.visited)
	m.regions = maps.Clone(s.regions)
	m.placements = maps.Clone(s.placements)
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	m.generation++
	for _, job := range m.pending {
		job.stopPreparation()
	}
	clear(m.pending)
	m.resumeReads = m.resumeReads[:0]
	m.barrierHeld = s.barrier
	for _, id := range slices.SortedFunc(maps.Keys(s.pending), compareLevelIDs) {
		cp := *s.pending[id]
		if cp.rawBytes != nil && cp.err == nil {
			cp.ready = false
		}
		m.generation++
		cp.generation = m.generation
		m.pending[id] = &cp
		if !cp.ready && cp.err == nil {
			m.resumeReads = append(m.resumeReads, id)
		}
	}
	m.updateBarrierLocked(true)
}

func (m *LevelManager) resumePending(ctx *engine.Context) {
	for _, id := range m.resumeReads {
		m.pendingMu.Lock()
		job := m.pending[id]
		if job == nil || job.ready || job.err != nil {
			m.pendingMu.Unlock()
			continue
		}
		data, gen, sceneID := job.rawBytes, job.generation, job.sceneAsset
		m.pendingMu.Unlock()
		if data != nil {
			ctx.Engine.Jobs().Submit(func() { m.DeliverPreparedBytes(id, gen, data, nil) })
		} else {
			m.startRegionRead(ctx, id, gen, sceneID)
		}
	}
	m.resumeReads = m.resumeReads[:0]
}

// Hash authoritative state only. Wall-clock completion of a worker can vary before its requested activation tick; it has no effect on the simulated world.
func (m *LevelManager) Hash(h *rewind.Hasher) {
	node := func(id ids.NodeID) { h.U64(id.Hi); h.U64(id.Lo) }
	node(m.pendingPlacement)
	h.Bool(m.pendingPortal != nil)
	if p := m.pendingPortal; p != nil {
		node(ids.NodeID(p.TargetScene.ID))
		h.String(p.TargetSpawn)
		h.String(p.TargetInstance)
		h.String(p.Transition)
	}
	h.Int(m.portalCooldown)
	h.String(m.arrivalSpawn)
	h.Int(len(m.active))
	for _, id := range slices.SortedFunc(maps.Keys(m.active), compareLevelIDs) {
		a := m.active[id]
		node(id)
		node(ids.NodeID(a.SceneAsset))
		h.Int(len(a.AuthoredNodes))
		for _, n := range slices.SortedFunc(maps.Keys(a.AuthoredNodes), compareLevelIDs) {
			node(n)
			node(a.AuthoredNodes[n])
		}
	}
	h.Int(len(m.visited))
	for _, id := range slices.SortedFunc(maps.Keys(m.visited), compareLevelIDs) {
		d := m.visited[id]
		node(id)
		node(ids.NodeID(d.SceneAsset))
		h.String(d.objectState)
		h.Int(len(d.DestroyedNodes))
		for _, n := range d.DestroyedNodes {
			node(n)
		}
		h.Int(len(d.NodeTransforms))
		for _, n := range slices.SortedFunc(maps.Keys(d.NodeTransforms), compareLevelIDs) {
			tr := d.NodeTransforms[n]
			node(n)
			h.F32(tr.Position.X)
			h.F32(tr.Position.Y)
			h.F32(tr.Scale.X)
			h.F32(tr.Scale.Y)
			h.F32(tr.Rotation)
		}
		h.Int(len(d.NodeEnabled))
		for _, n := range slices.SortedFunc(maps.Keys(d.NodeEnabled), compareLevelIDs) {
			node(n)
			h.Bool(d.NodeEnabled[n])
		}
		h.Int(len(d.TileChunks))
		for _, n := range slices.SortedFunc(maps.Keys(d.TileChunks), compareLevelIDs) {
			node(n)
			h.String(d.TileChunks[n])
			terrain, ok := d.terrain[n]
			h.Bool(ok)
			if ok {
				h.String(terrain.intGrid)
				h.String(terrain.locked)
				h.Bool(terrain.hasElevation)
				if terrain.hasElevation {
					node(ids.NodeID(terrain.profile))
					h.String(terrain.recipe)
					h.String(terrain.noiseOwned)
				}
			}
		}
	}
	for _, regions := range []map[ids.NodeID]*streamRegion{m.regions, m.placements} {
		h.Int(len(regions))
		for _, id := range slices.SortedFunc(maps.Keys(regions), compareLevelIDs) {
			node(id)
			r := regions[id]
			node(r.instance)
			node(ids.NodeID(r.asset))
			h.String(r.name)
		}
	}
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	h.Int(len(m.pending))
	for _, id := range slices.SortedFunc(maps.Keys(m.pending), compareLevelIDs) {
		j := m.pending[id]
		node(id)
		node(ids.NodeID(j.sceneAsset))
		h.U64(j.targetTick)
		h.U32(j.parent.Index)
		h.U32(j.parent.Gen)
		h.F32(j.transform.Position.X)
		h.F32(j.transform.Position.Y)
		h.F32(j.transform.Rotation)
		h.F32(j.transform.Scale.X)
		h.F32(j.transform.Scale.Y)
	}
}

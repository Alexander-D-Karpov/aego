package tiles

import (
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
)

// RequestLoad and RequestUnload are consumed at the fixed boundary.
func (p *SceneInstance) RequestLoad()   { p.requested = true; p.retry = p.State == LevelFailed }
func (p *SceneInstance) RequestUnload() { p.requested = false }

type placementName struct {
	parent ids.NodeID
	name   string
}

func (m *LevelManager) indexPlacements() {
	if m.placementNames == nil {
		m.placementNames = make(map[placementName]ids.NodeID)
		m.wantedPlacements = make(map[ids.NodeID]bool)
	}
	if m.placements == nil {
		m.placements = make(map[ids.NodeID]*streamRegion)
	}
	clear(m.placementNames)
	clear(m.wantedPlacements)
	m.placementOwners = m.placementOwners[:0]
	scene.Query1[SceneInstance](m.scene).Each(func(h scene.NodeHandle, p *SceneInstance) {
		id := m.scene.ID(h)
		m.placementOwners = append(m.placementOwners, id)
		if p.LoadMode == LoadStreamed && p.InstanceID != "" {
			k := placementName{m.regionOf(h), p.InstanceID}
			if _, exists := m.placementNames[k]; exists {
				id = ids.NodeID{}
			}
			m.placementNames[k] = id
		}
	})
	slices.SortFunc(m.placementOwners, compareLevelIDs)
}

func (m *LevelManager) beginRegion(ctx *engine.Context, h scene.NodeHandle, asset ids.AssetID, name string) (*streamRegion, LevelState) {
	fail := func(code, reason string) (*streamRegion, LevelState) {
		if ctx.Engine != nil {
			ctx.Engine.Log().Log("tiles", log.Error, code+" "+reason, log.F("placement", m.scene.ID(h).String()), log.F("scene", asset.String()), log.F("instance", name))
		}
		// A rejected request owns no instance. A later retry must not release the existing placement that caused an identity conflict.
		return &streamRegion{asset: asset, name: name}, LevelFailed
	}
	depth := 0
	for parent := h; !parent.IsZero(); parent = m.scene.Parent(parent) {
		if level := m.active[m.scene.ID(parent)]; level != nil {
			depth++
			if depth >= MaxSceneDepth || level.SceneAsset == asset {
				return fail(CodeLevelCycle, "scene placement repeats an ancestor or exceeds the nesting limit")
			}
		}
	}
	instance := regionInstance(m.scene.ID(h), name)
	// Authored numeric IDs are local to a scene asset. Each active copy of that asset has its own namespace, including its nested placements.
	if parentID := m.regionOf(h); !parentID.IsZero() {
		if explicit, err := ids.ParseNodeID(name); err == nil && !explicit.IsZero() {
			instance = ids.DeriveNodeID(parentID, explicit)
		}
	}
	m.pendingMu.Lock()
	busy := len(m.pending) >= 4
	duplicate := m.pending[instance] != nil
	m.pendingMu.Unlock()
	if duplicate || !m.scene.Handle(instance).IsZero() {
		return fail(CodeInstanceConflict, "level instance identity is already in use")
	}
	if busy || ctx.Engine == nil {
		return nil, LevelUnloaded
	}
	gen := m.RequestAsyncLoad(instance, asset, h, scene.IdentityTransform(), ctx.Tick+1)
	m.startRegionRead(ctx, instance, gen, asset)
	return &streamRegion{instance: instance, asset: asset, name: name}, LevelLoading
}

func (m *LevelManager) releasePlacement(id ids.NodeID, r *streamRegion) bool {
	if !m.releaseOwnedRegion(id, r) {
		return false
	}
	delete(m.placements, id)
	return true
}

func (m *LevelManager) stepPlacements(ctx *engine.Context) {
	sc := m.scene
	for _, id := range m.placementOwners {
		h := sc.Handle(id)
		p, ok := scene.Get[SceneInstance](sc, h)
		if !ok || !sc.EffectiveEnabled(h) {
			continue
		}
		r := m.placements[id]
		if r != nil && (r.asset != p.Scene.ID || r.name != p.InstanceID || p.retry && p.State == LevelFailed) {
			if !m.releasePlacement(id, r) {
				continue
			}
			r = nil
			p, ok = scene.Get[SceneInstance](sc, h)
			if !ok {
				continue
			}
			p.State = LevelUnloaded
		}
		p.retry = false
		wanted := id == m.pendingPlacement || p.LoadMode == LoadEager || p.LoadMode == LoadOnDemand && p.requested || p.LoadMode == LoadStreamed && m.wantedPlacements[id]
		if !wanted && !(p.KeepLoaded && r != nil && p.State != LevelFailed) || p.Scene.ID.IsZero() {
			if r != nil && !m.releasePlacement(id, r) {
				continue
			}
			if current, ok := scene.Get[SceneInstance](sc, h); ok {
				current.State = LevelUnloaded
			}
			continue
		}
		if r == nil {
			var state LevelState
			r, state = m.beginRegion(ctx, h, p.Scene.ID, p.InstanceID)
			p.State = state
			if r != nil {
				m.placements[id] = r
			}
			continue
		}
		if active := m.active[r.instance]; active != nil && sc.Parent(active.RootHandle) == h {
			p.State = LevelActive
			continue
		}
		m.pendingMu.Lock()
		job := m.pending[r.instance]
		pending := job != nil && job.parent == h
		m.pendingMu.Unlock()
		if pending {
			p.State = LevelLoading
		} else {
			p.State = LevelFailed
		}
	}
	m.placementOwners = m.placementOwners[:0]
	for id := range m.placements {
		h := sc.Handle(id)
		if _, ok := scene.Get[SceneInstance](sc, h); !ok || !sc.EffectiveEnabled(h) {
			m.placementOwners = append(m.placementOwners, id)
		}
	}
	slices.SortFunc(m.placementOwners, compareLevelIDs)
	for _, id := range m.placementOwners {
		if r := m.placements[id]; r != nil && m.releasePlacement(id, r) {
			if p, ok := scene.Get[SceneInstance](sc, sc.Handle(id)); ok {
				p.State = LevelUnloaded
			}
		}
	}
}

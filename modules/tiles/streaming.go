package tiles

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
)

var errSceneReader = errors.New("resolver cannot prepare streamed scenes")

type streamRegion struct {
	instance ids.NodeID
	asset    ids.AssetID
	name     string
}

// A region is placed in its owner's local space. Its stable instance ID survives unload.
func regionInstance(owner ids.NodeID, name string) ids.NodeID {
	if id, err := ids.ParseNodeID(name); err == nil && !id.IsZero() {
		return id
	}
	sum := sha256.Sum256([]byte("tiles.region/" + name))
	return ids.DeriveNodeID(owner, ids.NodeID{Hi: binary.BigEndian.Uint64(sum[:8]), Lo: binary.BigEndian.Uint64(sum[8:16])})
}

func (m *LevelManager) stepStreamingAreas(ctx *engine.Context) {
	sc := m.scene
	m.indexPlacements()
	targetsReady := false
	// Releasing a region may flush a subtree containing other area components. Finish walking the component store before changing its membership.
	m.areaOwners = m.areaOwners[:0]
	scene.Query1[StreamingArea2D](sc).Each(func(h scene.NodeHandle, _ *StreamingArea2D) {
		m.areaOwners = append(m.areaOwners, sc.ID(h))
	})
	slices.SortFunc(m.areaOwners, compareLevelIDs)
	step := func(owner ids.NodeID) {
		h := sc.Handle(owner)
		area, ok := scene.Get[StreamingArea2D](sc, h)
		if !ok {
			return
		}
		placementID, hasPlacement := m.placementNames[placementName{m.regionOf(h), area.TargetInstance}]
		if !placementID.IsZero() && !area.TargetScene.ID.IsZero() {
			placement, _ := scene.Get[SceneInstance](sc, sc.Handle(placementID))
			if placement == nil || placement.Scene.ID != area.TargetScene.ID {
				placementID = ids.NodeID{}
			}
		}
		region := m.regions[owner]
		if region != nil && (region.asset != area.TargetScene.ID || region.name != area.TargetInstance || hasPlacement) {
			if !m.releaseRegion(owner, region) {
				return
			}
			region = nil
		}
		enabled := sc.EffectiveEnabled(h) && (!area.TargetScene.ID.IsZero() || !placementID.IsZero())
		if enabled && !targetsReady {
			m.targets = m.targets[:0]
			var seats [localplay.MaxSeats]ids.NodeID
			if ctx != nil && ctx.World != nil {
				if session, ok := engine.ServiceOf[localplay.Session](ctx.World, localplay.ServiceID); ok {
					for i := range session.Players() {
						seat := session.Seat(i)
						seats[i] = seat.Actor
						if node := sc.Handle(seat.Actor); seat.Occupied() && !seat.Actor.IsZero() && sc.EffectiveEnabled(node) {
							m.targets = append(m.targets, sc.WorldPosition(node))
						}
					}
				}
			}
			// Reading a position can refresh the enabled flags, so candidates are visited in tree order.
			players, marked := sc.Tagged("Player"), sc.Tagged("StreamTarget")
			few := len(players)+len(marked) <= 16
			for _, node := range sc.PreOrder() {
				target := sc.Name(node) == "Player"
				if !target && few {
					target = slices.Contains(players, node) || slices.Contains(marked, node)
				} else if !target {
					target = sc.HasTag(node, "Player") || sc.HasTag(node, "StreamTarget")
				}
				if target && sc.EffectiveEnabled(node) && !slices.Contains(seats[:], sc.ID(node)) {
					m.targets = append(m.targets, sc.WorldPosition(node))
				}
			}
			targetsReady = true
		}
		wanted := false
		if enabled {
			margin := max(area.LoadMargin, 0)
			if region != nil || m.placements[placementID] != nil {
				margin = max(margin, area.UnloadMargin)
				wanted = area.KeepLoaded
			}
			b := area.Bounds
			b = mathx.Rect{X: b.X - margin, Y: b.Y - margin, W: b.W + 2*margin, H: b.H + 2*margin}
			if inv, ok := sc.World(h).Inverse(); ok {
				for _, p := range m.targets {
					if b.Contains(inv.Apply(p)) {
						wanted = true
						break
					}
				}
			}
		}
		if hasPlacement {
			if wanted && !placementID.IsZero() {
				m.wantedPlacements[placementID] = true
			}
			return
		}
		if !wanted {
			if region != nil {
				m.releaseRegion(owner, region)
			}
			return
		}
		if region != nil || ctx.Engine == nil {
			return
		}
		region, _ = m.beginRegion(ctx, h, area.TargetScene.ID, area.TargetInstance)
		if region != nil {
			if m.regions == nil {
				m.regions = make(map[ids.NodeID]*streamRegion)
			}
			m.regions[owner] = region
		}
	}
	for _, owner := range m.areaOwners {
		step(owner)
	}
	m.areaOwners = m.areaOwners[:0]
	for owner := range m.regions {
		h := sc.Handle(owner)
		if _, ok := scene.Get[StreamingArea2D](sc, h); !ok || !sc.EffectiveEnabled(h) {
			m.areaOwners = append(m.areaOwners, owner)
		}
	}
	slices.SortFunc(m.areaOwners, compareLevelIDs)
	for _, owner := range m.areaOwners {
		if region := m.regions[owner]; region != nil {
			m.releaseRegion(owner, region)
		}
	}
	m.stepPlacements(ctx)
}

func (m *LevelManager) releaseRegion(owner ids.NodeID, r *streamRegion) bool {
	if !m.releaseOwnedRegion(owner, r) {
		return false
	}
	delete(m.regions, owner)
	return true
}

// A failed placement can linger while a different owner acquires the same explicit ID. Only the requesting parent may cancel or unload that work.
func (m *LevelManager) releaseOwnedRegion(owner ids.NodeID, r *streamRegion) bool {
	if r.instance.IsZero() {
		return true
	}
	if active := m.active[r.instance]; active != nil && m.scene.ID(m.scene.Parent(active.RootHandle)) == owner && !m.UnloadLevelInstance(r.instance) {
		return false
	}
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	if job := m.pending[r.instance]; job != nil && m.scene.ID(job.parent) == owner {
		job.stopPreparation()
		job.cancelled = true
		delete(m.pending, r.instance)
		m.updateBarrierLocked(true)
	}
	return true
}

func (m *LevelManager) startRegionRead(ctx *engine.Context, id ids.NodeID, gen uint64, sceneID ids.AssetID) {
	source, ok := m.scene.Resolver().(asset.SceneReadSource)
	if !ok {
		m.DeliverPreparedBytes(id, gen, nil, errSceneReader)
		return
	}
	read, err := source.PrepareSceneRead(sceneID)
	if err != nil {
		m.DeliverPreparedBytes(id, gen, nil, err)
		return
	}
	ctx.Engine.Jobs().Submit(func() {
		raw, err := read()
		m.DeliverPreparedBytes(id, gen, raw, err)
	})
}

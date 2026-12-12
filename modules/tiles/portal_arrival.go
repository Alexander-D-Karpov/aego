package tiles

import (
	"aego/core/ids"
	"aego/core/log"
	"aego/engine"
	"aego/scene"
)

// A placement name is local to the scene containing the portal. A scene-only
// destination is handled by the host's top-level scene transition.
func (m *LevelManager) enterPlacedPortal(ctx *engine.Context, portal scene.NodeHandle, dest *Portal2D) bool {
	sc := m.scene
	parent := m.regionOf(portal)
	var owner scene.NodeHandle
	matches := 0
	scene.Query1[SceneInstance](sc).Each(func(h scene.NodeHandle, p *SceneInstance) {
		if p.InstanceID == dest.TargetInstance && m.regionOf(h) == parent {
			matches++
			owner = h
		}
	})
	if matches == 0 && !dest.TargetScene.ID.IsZero() {
		return false
	}
	if matches != 1 {
		m.portalWarning(ctx, "missing or ambiguous destination instance", dest.TargetInstance)
		return true
	}
	m.pendingPlacement, m.pendingPortal = sc.ID(owner), dest
	m.finishPlacedArrival(ctx)
	return true
}

func (m *LevelManager) finishPlacedArrival(ctx *engine.Context) {
	sc, dest := m.scene, m.pendingPortal
	owner := sc.Handle(m.pendingPlacement)
	p, ok := scene.Get[SceneInstance](sc, owner)
	switch {
	case !ok || !sc.EffectiveEnabled(owner) || p.InstanceID != dest.TargetInstance || p.Scene.ID.IsZero() || (!dest.TargetScene.ID.IsZero() && dest.TargetScene.ID != p.Scene.ID):
		m.portalWarning(ctx, "missing, disabled or mismatched destination instance", dest.TargetInstance)
	case p.State == LevelFailed:
		m.portalWarning(ctx, "destination instance failed to load", dest.TargetInstance)
	default:
		r := m.placements[m.pendingPlacement]
		if r == nil || r.asset != p.Scene.ID || m.active[r.instance] == nil {
			if p.LoadMode == LoadOnDemand {
				p.RequestLoad()
			}
			return
		}
		if sc.Parent(m.active[r.instance].RootHandle) != owner {
			m.portalWarning(ctx, "destination instance belongs to a different placement", dest.TargetInstance)
		} else if m.arriveAtSpawn(ctx, r.instance, dest.TargetSpawn) {
			m.startArrivalEffect(*dest)
		}
	}
	m.pendingPlacement, m.pendingPortal = ids.NodeID{}, nil
	m.portalCooldown = 60
}

func (m *LevelManager) portalWarning(ctx *engine.Context, message, target string) {
	if ctx.Engine != nil {
		ctx.Engine.Log().Log("tiles", log.Warn, CodeMissingPortal+" "+message, log.F("target", target))
	}
}

func (m *LevelManager) arriveAtSpawn(ctx *engine.Context, region ids.NodeID, name string) bool {
	sc := m.scene
	sc.UpdateTransforms()
	var target scene.NodeHandle
	matches := 0
	scene.Query1[SpawnPoint2D](sc).Each(func(h scene.NodeHandle, p *SpawnPoint2D) {
		if p.SpawnID == name && sc.EffectiveEnabled(h) && m.regionOf(h) == region {
			target = h
			matches++
		}
	})
	if matches != 1 {
		m.portalWarning(ctx, "expected one enabled spawn in the destination instance", name)
		return false
	}
	if player, ok := findPortalTraveler(sc); ok {
		inverse, valid := sc.World(sc.Parent(player)).Inverse()
		if !valid {
			m.portalWarning(ctx, "traveler parent has a singular transform", name)
			return false
		}
		sc.SetPosition(player, inverse.Apply(sc.WorldPosition(target)))
		return true
	}
	return false
}

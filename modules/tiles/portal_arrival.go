package tiles

import (
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
)

// A placement name is local to the scene containing the portal. A scene-only destination is handled by the host's top-level scene transition.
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

func (m *LevelManager) stepPortals(ctx *engine.Context, sc *scene.Scene) bool {
	if m.portalQueued {
		return true
	}
	if m.arrivalSpawn != "" {
		want := m.arrivalSpawn
		m.arrivalSpawn = ""
		m.arriveAtSpawn(ctx, ids.NodeID{}, want)
	}
	if !m.pendingPlacement.IsZero() {
		m.finishPlacedArrival(ctx)
		return false
	}
	if m.portalCooldown > 0 {
		m.portalCooldown--
		return false
	}
	hit := m.pendingPortal
	if hit == nil {
		var owner scene.NodeHandle
		hit, owner = touchedPortal(sc)
		if hit != nil && hit.TargetInstance != "" && m.enterPlacedPortal(ctx, owner, hit) {
			m.portalCooldown = 60
			return false
		}
	}
	if hit == nil {
		return false
	}
	host, ok := engine.ServiceOf[persistence.Host](ctx.World, persistence.HostID)
	if !ok || host == nil {
		return false
	}
	if ctx.World.Replaying() {
		// The timeline owns scene swaps during replay. Never enqueue a live callback.
		return true
	}
	m.pendingPortal = hit
	m.portalQueued = true
	m.portalRequest++
	request := m.portalRequest
	arrival := *hit
	sourceWorld := ctx.World
	targetID := hit.TargetScene.ID
	eng := ctx.Engine
	call := func() {
		if !m.portalQueued || request != m.portalRequest || LevelsOf(sourceWorld) != m {
			return
		}
		m.portalQueued = false
		m.pendingPortal = nil
		m.portalCooldown = 60
		world := sourceWorld
		if music, ok := engine.ServiceOf[persistence.PortalMusic](world, persistence.PortalMusicID); ok {
			if resume := music.HoldPortalMusic(); resume != nil {
				defer func() { resume(world) }()
			}
		}
		var carry func(localplay.Session)
		if current, ok := engine.ServiceOf[localplay.Handoff](world, localplay.ServiceID); ok {
			carry = current.KeepSeats()
		}
		arrive := func(destination *engine.World) {
			if carry != nil {
				if next, ok := engine.ServiceOf[localplay.Session](destination, localplay.HandoffID); ok {
					carry(next)
				}
			}
			if dest := LevelsOf(destination); dest != nil {
				dest.arrivalSpawn = arrival.TargetSpawn
				dest.startArrivalEffect(arrival)
			}
		}
		var err error
		if player, ok := host.(persistence.PortalHost); ok {
			err = player.LoadPortal(targetID, arrive)
		} else {
			err = host.LoadScene(targetID)
		}
		if err != nil {
			if eng != nil {
				eng.Log().Log("tiles", log.Error, CodeMissingPortal+" portal destination failed to load", log.F("error", err.Error()))
			}
			return
		}
		if owner, ok := host.(interface{ World() *engine.World }); ok {
			world = owner.World()
		}
		if _, recorded := host.(persistence.PortalHost); !recorded {
			if dest := LevelsOf(world); dest != nil && dest.scene != sc {
				arrive(world)
			}
		}
	}
	if ctx.Engine != nil {
		ctx.Engine.Jobs().OnMain(call)
	} else {
		call()
	}
	return true
}

func touchedPortal(sc *scene.Scene) (*Portal2D, scene.NodeHandle) {
	ph, ok := findPortalTraveler(sc)
	if !ok {
		return nil, scene.NodeHandle{}
	}
	ppos := sc.WorldPosition(ph)
	var hit *Portal2D
	var owner scene.NodeHandle
	scene.Query1[Portal2D](sc).Each(func(h scene.NodeHandle, p *Portal2D) {
		if hit != nil || !sc.EffectiveEnabled(h) || (p.TargetScene.ID.IsZero() && p.TargetInstance == "") {
			return
		}
		pos := sc.WorldPosition(h)
		dx := ppos.X - pos.X
		dy := ppos.Y - pos.Y
		if dx*dx+dy*dy <= 1.1*1.1 {
			cp := *p
			hit, owner = &cp, h
		}
	})
	return hit, owner
}

package tiles

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"aego/asset"
	"aego/contracts/localplay"
	"aego/contracts/motion2d"
	"aego/contracts/persistence"
	"aego/contracts/physics2d"
	"aego/contracts/shapes2d"
	"aego/core/clock"
	"aego/core/ids"
	"aego/core/log"
	"aego/core/mathx"
	"aego/engine"
	"aego/engine/module"
	"aego/engine/problems"
	"aego/format/aetext"
	"aego/render/material"
	"aego/render/shader"
	"aego/render/sprite"
	"aego/save"
	"aego/scene"
	"aego/scene/frame"
	"aego/schema"
	"aego/script/bind"
)

const (
	ID                  = "tiles"
	ScriptModule        = "aego/tiles"
	SystemFixed         = ID + ".fixed"
	SystemExtract       = ID + ".extract"
	tilesShapeProvider  = ID + ".shapes"
	CodeMissingTile     = "TIL001"
	CodeInvalidGeometry = "TIL002"
	CodeMissingTerrain  = "TIL003"
	CodeImportFormat    = "TIL004"
	CodeImportLoss      = "TIL005"
	CodeLDtkBakedRules  = "TIL006"
	IconGenerate        = "tiles.generate"
	IconPath            = "tiles.path"
)

type Module struct{}

func New() Module { return Module{} }

func (Module) IconDir() string { return "modules/tiles/res/icons/src" }

func (Module) Info() module.Info {
	return module.Info{
		ID:          ID,
		Version:     engine.Version,
		Builtin:     true,
		DisplayName: "Tiles & Navigation 2D",
		DocsOrder:   45,
		DocsIcon:    "cat.tiles",
		Codes: []string{
			CodeMissingTile, CodeInvalidGeometry, CodeMissingTerrain,
			CodeImportFormat, CodeImportLoss, CodeLDtkBakedRules,
			CodeMissingPortal, CodeLevelCycle, CodeDupSpawn, CodeInstanceConflict,
		},
	}
}

func (Module) Register(r *module.Registry) error {
	if err := module.Enum[Projection](r, "tiles.Projection",
		schema.EnumValue{Name: "ortho", Value: int64(ProjOrtho)},
		schema.EnumValue{Name: "diamondIso", Value: int64(ProjDiamondIso)},
	); err != nil {
		return err
	}
	if err := module.Enum[SortMode](r, "tiles.SortMode",
		schema.EnumValue{Name: "chunkBatch", Value: int64(SortChunkBatch)},
		schema.EnumValue{Name: "depthY", Value: int64(SortDepthY)},
	); err != nil {
		return err
	}
	if err := module.Struct[TerrainPattern](r, schema.Name("tiles.TerrainPattern"),
		schema.Doc("Maps an IntGrid value and its eight neighbors to a tile in the layer TileSet."),
		schema.FieldDoc("value", "Nonzero logical IntGrid value."),
		schema.FieldDoc("required", "Required neighboring cells with the same value, clockwise from north."),
		schema.FieldDoc("forbidden", "Neighbor bits that must be clear."),
		schema.FieldDoc("tile", "TileID selected when the pattern matches.")); err != nil {
		return err
	}
	if err := module.Component[Tilemap2D](r,
		schema.Name(NameTilemap),
		schema.Space(schema.Space2D),
		schema.FullClone(CloneTilemap2D),
		schema.Doc("Sparse 32x32 chunked 2D tilemap layer."),
		schema.FieldDoc("tileset", "Primary TileSet asset for this layer."),
		schema.FieldDoc("material", "Optional sprite-domain material."),
		schema.FieldDoc("projection", "Grid projection: ortho or diamondIso."),
		schema.FieldDoc("cellSize", "Logical cell dimensions in world units."),
		schema.FieldDoc("origin", "Layer grid origin in node-local coordinates."),
		schema.FieldDoc("sort", "chunkBatch for ground layers, depthY for Y-sorted walls and iso props."),
		schema.FieldDoc("sortOrigin", "Vertical foot anchor offset in world units for depthY sorting."),
		schema.FieldDoc("oversizeMargin", "Extra culling margin in world units for tiles larger than one cell."),
		schema.FieldDoc("layer", "Sorting layer."),
		schema.FieldDoc("order", "Base painter order inside the layer."),
		schema.FieldDoc("tint", "Layer color multiplier."),
		schema.FieldDoc("opacity", "Layer alpha multiplier in [0, 1]."),
		schema.FieldDoc("blend", "Blend mode: premultiplied, opaque or additive."),
		schema.FieldDoc("filter", "Sampling filter: nearest or linear."),
		schema.FieldDoc("chunkData", "Encoded sparse 32x32 chunks."),
		schema.FieldDoc("terrainPatterns", "Ordered terrain rules for baking logical cells into this layer. The first matching rule wins."),
		schema.FieldDoc("intGridData", "Encoded logical IntGrid cells."),
		schema.FieldDoc("noiseProfile", "Source NoiseProfile used for the last elevation bake."),
		schema.FieldDoc("terrainBakeData", "Generated terrain tiles retained to identify hand edits during regeneration."),
		schema.FieldDoc("ldtkImportData", "LDtk level and layer IIDs, destination TileSet and previous visual and logical cells for reimport."),
		schema.FieldDoc("tiledImportData", "Source layer identity, tile mapping and previous Tiled cells for three-way reimport."),
		schema.FieldDoc("caveBakeData", "Generated cave tiles retained as a baseline for preserving manual edits."),
		schema.FieldDoc("noiseRecipe", "Captured versioned elevation field and global cell-center crop."),
		schema.FieldDoc("noiseBakeData", "Generated IntGrid baseline used to preserve hand edits when rebaking an elevation mask."),
		schema.FieldDoc("lockedData", "Encoded manual override locks."),
		schema.Persist("ldtkImportData", "tiledImportData", "chunkData", "intGridData", "lockedData", "noiseProfile", "noiseRecipe", "noiseBakeData", "caveBakeData", "terrainBakeData"),
	).Category("Tiles").Display("Tilemap 2D").Icon("tiles.tilemap").Default(DefaultTilemap2D).
		Validate(validateTilemap).Template("Tilemap 2D", nil).Err(); err != nil {
		return err
	}
	if err := module.Component[TilemapCollider2D](r,
		schema.Name(NameTilemapCollider),
		schema.Space(schema.Space2D),
		schema.Doc("Generates merged convex and chain collision shapes from Tilemap2D cells."),
		schema.FieldDoc("enabled", "Enable collision generation for this tilemap layer."),
		schema.FieldDoc("layer", "Physics collision layer."),
		schema.FieldDoc("mask", "Physics collision mask."),
		schema.FieldDoc("friction", "Default surface friction."),
		schema.FieldDoc("restitution", "Default surface restitution."),
		schema.FieldDoc("oneWay", "Treat generated surfaces as one-way platforms."),
		schema.FieldDoc("useOccluders", "Expose tile occluder contours to 2D shadow casting."),
	).Requires(NameTilemap).Category("Tiles").Display("Tilemap Collider 2D").Icon("tiles.collider").Default(DefaultTilemapCollider2D).Err(); err != nil {
		return err
	}
	if err := module.Enum[TangentMode](r, "tiles.TangentMode",
		schema.EnumValue{Name: "free", Value: int64(TangentFree)},
		schema.EnumValue{Name: "aligned", Value: int64(TangentAligned)},
		schema.EnumValue{Name: "mirrored", Value: int64(TangentMirrored)},
	); err != nil {
		return err
	}
	if err := module.Enum[LoadMode](r, "tiles.LoadMode",
		schema.EnumValue{Name: "eager", Value: int64(LoadEager)},
		schema.EnumValue{Name: "onDemand", Value: int64(LoadOnDemand)},
		schema.EnumValue{Name: "streamed", Value: int64(LoadStreamed)},
	); err != nil {
		return err
	}
	if err := module.Enum[LevelState](r, "tiles.LevelState",
		schema.EnumValue{Name: "unloaded", Value: int64(LevelUnloaded)},
		schema.EnumValue{Name: "loading", Value: int64(LevelLoading)},
		schema.EnumValue{Name: "ready", Value: int64(LevelReady)},
		schema.EnumValue{Name: "active", Value: int64(LevelActive)},
		schema.EnumValue{Name: "failed", Value: int64(LevelFailed)},
	); err != nil {
		return err
	}
	if err := module.Struct[PolygonVertex](r,
		schema.Name("tiles.PolygonVertex"),
		schema.Doc("A vertex of PolygonMesh2D with a stable identifier."),
		schema.FieldDoc("id", "Stable vertex identifier preserved across edits."),
		schema.FieldDoc("position", "Vertex position in node-local coordinates."),
		schema.FieldDoc("uv", "Texture coordinates at this vertex."),
		schema.FieldDoc("color", "Vertex color tint."),
	); err != nil {
		return err
	}
	if err := module.Struct[BezierPoint](r,
		schema.Name("tiles.BezierPoint"),
		schema.Doc("Control point of a cubic Bezier curve."),
		schema.FieldDoc("position", "Anchor position in local coordinates."),
		schema.FieldDoc("in", "Incoming tangent handle relative to position."),
		schema.FieldDoc("out", "Outgoing tangent handle relative to position."),
		schema.FieldDoc("mode", "Handle constraint: free, aligned or mirrored."),
	); err != nil {
		return err
	}
	if err := module.Struct[Curve2D](r,
		schema.Name("tiles.Curve2D"),
		schema.Doc("Open or closed 2D cubic Bezier path with cached arc-length sampling."),
		schema.FieldDoc("points", "Ordered Bezier control points."),
		schema.FieldDoc("closed", "Connect the last point back to the first."),
		schema.FieldDoc("subdivisions", "Samples per segment for arc-length evaluation."),
	); err != nil {
		return err
	}
	polygon := module.Component[PolygonMesh2D](r,
		schema.Name(NamePolygonMesh),
		schema.Space(schema.Space2D),
		schema.Doc("Authored 2D polygon geometry with stable vertex IDs and optional convex collision decomposition."),
		schema.FieldDoc("vertices", "Ordered contour vertices with UVs and colors."),
		schema.FieldDoc("generateCollision", "Expose decomposed convex contours to 2D physics."),
		schema.FieldDoc("nextVertexID", "Monotonic counter for newly inserted vertices."),
	).Category("Tiles").Display("Polygon Mesh 2D").Icon("tiles.polygon").Default(DefaultPolygonMesh2D).Validate(validatePolygonMesh).CheckEdit((*PolygonMesh2D).Validate).Template("Polygon Mesh 2D", nil)
	polygon.Method2("SplitEdge", func(c *bind.Ctx, p *PolygonMesh2D, start int64, fraction float32) int64 {
		if start < 1 || start > math.MaxInt32 {
			c.Fail("polygon vertex ID is out of range")
			return 0
		}
		id, err := p.SplitEdge(int32(start), fraction)
		if err != nil {
			c.Fail(err.Error())
			return 0
		}
		return int64(id)
	}, bind.Params("startVertexID", "fraction"), bind.Doc("Inserts a vertex on this edge, interpolates UV and color, and returns its stable ID."))
	if err := polygon.Err(); err != nil {
		return err
	}
	if err := module.Component[SplineMesh2D](r,
		schema.Name(NameSplineMesh),
		schema.Space(schema.Space2D),
		schema.Doc("Ribbon mesh and matching collision quads generated along a 2D Bezier curve."),
		schema.FieldDoc("curve", "Underlying 2D Bezier spline."),
		schema.FieldDoc("width", "Strip width in world units."),
		schema.FieldDoc("miterLimit", "Maximum miter expansion ratio at sharp corners."),
		schema.FieldDoc("generateCollision", "Generate matching convex collision quads along the spline."),
	).Category("Tiles").Display("Spline Mesh 2D").Icon("tiles.spline").Default(DefaultSplineMesh2D).Template("Spline Mesh 2D", nil).Err(); err != nil {
		return err
	}
	placement := module.Component[SceneInstance](r,
		schema.Name(NameSceneInstance),
		schema.Space(schema.Space2D),
		schema.Doc("Mounts another scene asset inside a level instance namespace with independent loading and visited state."),
		schema.FieldDoc("scene", "Referenced scene asset."),
		schema.FieldDoc("instanceID", "Stable level instance identifier preserved across unload and reload."),
		schema.Runtime("state"),
		schema.FieldDoc("loadMode", "Loading policy: eager, onDemand or streamed."),
		schema.FieldDoc("keepLoaded", "Keep the instance resident once loaded."),
		schema.FieldDoc("state", "Current runtime loading state."),
	).Category("Levels").Display("Scene Instance").Icon("tiles.level").Default(DefaultSceneInstance).Validate(validateSceneInstance).Template("Scene Instance", nil)
	placement.Proc0("RequestLoad", func(_ *bind.Ctx, p *SceneInstance) { p.RequestLoad() }, bind.Doc("Requests an on-demand load on the next fixed step, or retries a failed placement."))
	placement.Proc0("RequestUnload", func(_ *bind.Ctx, p *SceneInstance) { p.RequestUnload() }, bind.Doc("Releases the on-demand request. Keep Loaded holds an active instance until the pin is cleared."))
	if err := placement.Err(); err != nil {
		return err
	}
	if err := module.Component[Portal2D](r,
		schema.Name(NamePortal),
		schema.Space(schema.Space2D),
		schema.Doc("Connects the current level to a target scene and spawn point."),
		schema.FieldDoc("targetScene", "Destination scene asset."),
		schema.FieldDoc("targetInstance", "Optional destination level instance identifier."),
		schema.FieldDoc("targetSpawn", "SpawnPoint2D identifier in the destination level."),
		schema.FieldDoc("transition", "Transition style such as fade or none."),
	).Category("Levels").Display("Portal 2D").Icon("tiles.portal").Default(DefaultPortal2D).Validate(validatePortal2D).Template("Portal 2D", nil).Err(); err != nil {
		return err
	}
	if err := module.Component[SpawnPoint2D](r,
		schema.Name(NameSpawnPoint),
		schema.Space(schema.Space2D),
		schema.Doc("Named entry point for portals and level starts."),
		schema.FieldDoc("spawnID", "Unique spawn point name inside this level."),
	).Category("Levels").Display("Spawn Point 2D").Icon("tiles.spawn").Default(DefaultSpawnPoint2D).Validate(validateSpawnPoint2D).Template("Spawn Point 2D", nil).Err(); err != nil {
		return err
	}
	if err := module.Component[StreamingArea2D](r,
		schema.Name(NameStreamingArea),
		schema.Space(schema.Space2D),
		schema.Doc("Defines a spatial region with load/unload hysteresis for level streaming."),
		schema.FieldDoc("targetScene", "Scene asset managed by this streaming region."),
		schema.FieldDoc("targetInstance", "Stable level instance identifier for visited state."),
		schema.FieldDoc("bounds", "Local bounding rectangle of the region."),
		schema.FieldDoc("loadMargin", "Extra distance outside bounds that triggers asynchronous loading."),
		schema.FieldDoc("unloadMargin", "Distance outside bounds before unloading (hysteresis)."),
		schema.FieldDoc("keepLoaded", "Prevent unloading once resident."),
	).Category("Levels").Display("Streaming Area 2D").Icon("tiles.stream").Default(DefaultStreamingArea2D).Template("Streaming Area 2D", nil).Err(); err != nil {
		return err
	}
	agent := module.Component[NavAgent2D](r,
		schema.Name(NameNavAgent),
		schema.FullClone(func(dst, src *NavAgent2D) {
			*dst = *src
			dst.waypoints = slices.Clone(src.waypoints)
			dst.meshQuery = src.meshQuery.Clone()
			dst.gridQuery = src.gridQuery.Clone()
		}),
		schema.Space(schema.Space2D),
		schema.Doc("Follows paths on tile grids or polygon navigation meshes and sends movement intents to the motion receiver."),
		schema.FieldDoc("speed", "Maximum movement speed in world units per second."),
		schema.FieldDoc("arrivalDistance", "Distance at which the agent considers the goal reached."),
		schema.FieldDoc("repathThreshold", "Minimum target displacement that triggers a new path query."),
		schema.FieldDoc("repathInterval", "Minimum fixed ticks between automatic repaths."),
		schema.FieldDoc("radius", "Clearance and neighbor avoidance radius."),
		schema.FieldDoc("patrolOffset", "Offset from the starting position to the far end of a repeating patrol. Zero disables patrol."),
		schema.FieldDoc("avoidanceEnabled", "Apply local separation from nearby NavAgent2D instances."),
		schema.FieldDoc("maxNeighbors", "Maximum nearby agents considered for avoidance."),
		schema.FieldDoc("blockedTimeout", "Seconds without progress before emitting a blocked event."),
		schema.FieldDoc("directTransform", "Move the node transform directly when no Motion2D receiver is present."),
	).Category("Navigation").Display("Nav Agent 2D").Icon("tiles.agent").Default(DefaultNavAgent2D).Template("Nav Agent 2D", nil)
	agent.Proc1("MoveTo", func(_ *bind.Ctx, a *NavAgent2D, goal mathx.Vec2) { a.MoveTo(goal) },
		bind.Params("goal"), bind.Doc("Requests a path to a world-space position on a fixed tick."))
	agent.Proc0("Stop", func(c *bind.Ctx, a *NavAgent2D) {
		motion, _ := engine.ServiceOf[motion2d.Receiver](c.World, motion2d.ServiceID)
		a.Stop(c.Recv, motion)
	}, bind.Doc("Stops following the current path and clears its movement intent."))
	agent.Proc0("Cancel", func(c *bind.Ctx, a *NavAgent2D) {
		motion, _ := engine.ServiceOf[motion2d.Receiver](c.World, motion2d.ServiceID)
		a.Cancel(c.Recv, motion)
	}, bind.Doc("Cancels the current request and clears its movement intent."))
	agent.Method0("PathStatus", func(_ *bind.Ctx, a *NavAgent2D) string { return a.Status().String() },
		bind.Doc("Returns the current navigation status."))
	agent.Method0("WaypointCount", func(_ *bind.Ctx, a *NavAgent2D) int64 { return int64(len(a.Waypoints())) },
		bind.Doc("Returns the number of positions in the current path."))
	agent.Method1("WaypointAt", func(c *bind.Ctx, a *NavAgent2D, index int64) mathx.Vec2 {
		if index < 0 || index >= int64(len(a.Waypoints())) {
			c.Fail("waypoint index outside the current path")
			return mathx.Vec2{}
		}
		return a.Waypoints()[index]
	}, bind.Params("index"), bind.Doc("Reads one world-space waypoint by zero-based index."))
	sys := &fixedSystem{
		arrived: agent.Signal0("Arrived", "Arrived fires when the character reaches its requested goal."),
		blocked: agent.Signal0("Blocked", "Blocked fires when motion makes no progress for the configured timeout."),
		failed:  agent.Signal0("Failed", "Failed fires when the path search reports an invalid or unreachable destination."),
	}
	if err := agent.Err(); err != nil {
		return err
	}

	if r.Bindings() != nil {
		installScripts(r.ScriptModule(ScriptModule))
	}

	r.SaveSection(ID+".levels", levelSaveSection{})
	r.System(engine.SystemDesc{
		ID: ID + ".streamingBarrier", Phase: engine.PhaseInput, Scope: engine.ScopePlay, Pause: engine.PauseAlways, System: streamingBarrierSystem{},
	})
	r.System(engine.SystemDesc{
		ID: ID + ".streamingDeadline", Phase: engine.PhaseFixedEnd, Scope: engine.ScopePlay, System: streamingBarrierSystem{deadline: true},
	})
	r.System(engine.SystemDesc{
		ID:     SystemFixed,
		Phase:  engine.PhasePrePhysics,
		Scope:  engine.ScopePlay,
		Before: []string{engine.AnchorIntents},
		System: sys,
	})
	r.System(engine.SystemDesc{
		ID:     SystemExtract,
		Phase:  engine.PhaseRender,
		Scope:  engine.ScopeWorld,
		Before: []string{frame.SystemSubmit},
		System: &extractSystem{},
	})
	r.System(engine.SystemDesc{ID: ID + ".portalFade", Phase: engine.PhaseRenderUI, Scope: engine.ScopePlay, Pause: engine.PauseAlways, After: []string{frame.SystemPresent}, Before: []string{frame.SystemOverlays}, System: portalFadeSystem{}})
	registerDocs(r)
	return nil
}

func (Module) AttachWorld(ctx *module.AttachContext) error {
	if ctx.World == nil || ctx.Scene == nil {
		return nil
	}
	var reg *shapes2d.Registry
	if val, exists := ctx.World.ServiceAny(shapes2d.ServiceID); exists {
		reg, _ = val.(*shapes2d.Registry)
	}
	if reg == nil {
		reg = shapes2d.NewRegistry()
		ctx.World.SetView(shapes2d.ServiceID, shapes2d.Provider(reg))
	}
	ctx.World.SetView(geometryRenderService, &geometryRenderer{entries: make(map[geometryKey]*uploadedGeometry)})
	ctx.World.SetView(shapes2d.OcclusionSourceID, shapes2d.OcclusionSource(&tileOcclusion{scene: ctx.Scene, chunks: make(map[shadowChunkKey]*shadowChunk)}))
	reg.Register(tilesShapeProvider, 20, &tileShapeProvider{scene: ctx.Scene})
	if ctx.Play {
		ctx.World.SetView(physics2d.StaticGeometryID, physics2d.StaticGeometry(&staticTiles{scene: ctx.Scene, cache: make(map[physics2d.StaticChunkID]*staticTileEntry)}))
		lm := NewLevelManager(ctx.World, ctx.Scene)
		ctx.World.SetService(LevelServiceID, lm)
	}
	return nil
}

func (Module) DetachWorld(ctx *module.AttachContext) {
	if ctx.World == nil {
		return
	}
	if g, ok := engine.ServiceOf[*geometryRenderer](ctx.World, geometryRenderService); ok {
		g.clear()
		ctx.World.RemoveService(geometryRenderService)
	}
	if reg, ok := engine.ServiceOf[*shapes2d.Registry](ctx.World, shapes2d.ServiceID); ok && reg != nil {
		ctx.World.RemoveService(shapes2d.OcclusionSourceID)
		reg.Unregister(tilesShapeProvider)
	}
	if ctx.Play {
		if lm := LevelsOf(ctx.World); lm != nil {
			lm.BumpGeneration()
		}
		ctx.World.RemoveService(physics2d.StaticGeometryID)
		ctx.World.RemoveService(LevelServiceID)
	}
}

func LevelsOf(w *engine.World) *LevelManager {
	if w == nil {
		return nil
	}
	lm, _ := engine.ServiceOf[*LevelManager](w, LevelServiceID)
	return lm
}

// Input still runs while fixed simulation waits for a level.
type streamingBarrierSystem struct{ deadline bool }

func (s streamingBarrierSystem) Run(ctx *engine.Context) {
	lm := LevelsOf(ctx.World)
	if lm == nil {
		return
	}
	if !s.deadline && len(lm.resumeReads) > 0 {
		lm.resumePending(ctx)
	}
	if s.deadline || lm.barrierHeld {
		lm.pendingMu.Lock()
		lm.updateBarrierLocked(true)
		lm.pendingMu.Unlock()
	}
}

type fixedSystem struct {
	arrived, blocked, failed module.Signal0
}

func (s *fixedSystem) Run(ctx *engine.Context) {
	if ctx.World == nil {
		return
	}
	lm := LevelsOf(ctx.World)
	if lm != nil {
		if err := lm.StepFixed(); err != nil && ctx.Engine != nil {
			ctx.Engine.Log().Log("tiles", log.Error, "level activation failed", log.F("error", err.Error()))
		}
	}
	if ctx.Time != nil && ctx.Time.Barrier() {
		return
	}
	if lm == nil || lm.scene == nil {
		return
	}
	sc := lm.scene
	lm.stepStreamingAreas(ctx)
	if lm.stepPortals(ctx, sc) {
		return
	}
	lm.prepareNavigation()
	motion, _ := engine.ServiceOf[motion2d.Receiver](ctx.World, motion2d.ServiceID)
	tick := uint64(0)
	if ctx.Time != nil {
		tick = ctx.Time.Tick()
	}
	lm.agentNodes = lm.agentNodes[:0]
	lm.neighbors = lm.neighbors[:0]
	scene.Query1[NavAgent2D](sc).Each(func(h scene.NodeHandle, ag *NavAgent2D) {
		if sc.EffectiveEnabled(h) {
			lm.agentNodes = append(lm.agentNodes, h)
			lm.neighbors = append(lm.neighbors, NeighborAgent{
				Position: sc.WorldPosition(h),
				Velocity: ag.Velocity(),
				Radius:   ag.Radius,
			})
		}
	})
	lm.neighborhood.build(lm.neighbors)
	// Rotate the first requester with simulation time.
	budget := &lm.agentBudget
	budget.queries, budget.expansions = maxAgentQueriesPerTick, maxAgentExpansionsPerTick
	for i := range lm.agentNodes {
		h := lm.agentNodes[(int(tick%uint64(len(lm.agentNodes)))+i)%len(lm.agentNodes)]
		ag, ok := scene.Get[NavAgent2D](sc, h)
		if !ok || !sc.EffectiveEnabled(h) {
			continue
		}
		nav := lm.agentNavigation(h, ag.Radius)
		if nav == nil {
			ag.StepFixed(sc, h, sc.WorldPosition(h), float32(ctx.Dt), tick, nil, motion, nil)
			continue
		}
		budget.agent = ag
		budget.Navigator2D = nav
		pos := sc.WorldPosition(h)
		var nearby []NeighborAgent
		if ag.AvoidanceEnabled {
			nearby = lm.neighborhood.around(pos, lm.neighbors)
		}
		switch ag.StepFixed(sc, h, pos, float32(ctx.Dt), tick, budget, motion, nearby) {
		case AgentEventArrived:
			s.arrived.Emit(ctx.World, h)
		case AgentEventBlocked:
			s.blocked.Emit(ctx.World, h)
		case AgentEventFailed:
			s.failed.Emit(ctx.World, h)
		}
	}
	budget.agent = nil
	budget.Navigator2D = nil
	for key, entry := range lm.meshes {
		if entry.seen != lm.navFrame {
			delete(lm.meshes, key)
		}
	}
}

type levelSaveSection struct{}

func (levelSaveSection) Version() int { return 1 }

func (levelSaveSection) Save(w *engine.World, wr *save.Writer) error {
	lm := LevelsOf(w)
	if lm == nil {
		return nil
	}
	root := wr.Node()
	var idsList []ids.NodeID
	for id := range lm.active {
		idsList = append(idsList, id)
	}
	for id := range lm.visited {
		if !slices.Contains(idsList, id) {
			idsList = append(idsList, id)
		}
	}
	slices.SortFunc(idsList, compareLevelIDs)
	for _, id := range idsList {
		diff, err := lm.visitedDiffChecked(id)
		if err != nil {
			return err
		}
		if diff == nil {
			continue
		}
		ln := &aetext.Node{
			Head:  "level",
			Label: diff.InstanceID.String(),
			Fields: []aetext.Field{
				{Name: "scene", Value: aetext.AssetRef(diff.SceneAsset.String())},
			},
		}
		if len(diff.DestroyedNodes) > 0 {
			vals := make([]aetext.Value, len(diff.DestroyedNodes))
			for i, d := range diff.DestroyedNodes {
				vals[i] = aetext.String(d.String())
			}
			ln.Fields = append(ln.Fields, aetext.Field{Name: "destroyed", Value: aetext.List(vals...)})
		}
		if diff.objectState != "" {
			objects, err := aetext.Parse([]byte(diff.objectState), "visited objects")
			if err != nil {
				return err
			}
			ln.Blocks = append(ln.Blocks, objects)
		}
		level := save.NewWriter(ln, nil)
		for _, nid := range slices.SortedFunc(maps.Keys(diff.NodeTransforms), compareLevelIDs) {
			tr := diff.NodeTransforms[nid]
			state := level.Block("node", nid.String())
			state.Vec2("position", tr.Position)
			state.Float("rotation", float64(tr.Rotation))
			state.Vec2("scale", tr.Scale)
			if en, ok := diff.NodeEnabled[nid]; ok {
				state.Bool("enabled", en)
			}
		}
		for _, nid := range slices.SortedFunc(maps.Keys(diff.TileChunks), compareLevelIDs) {
			state := level.Block("tiles", nid.String())
			state.String("chunkData", diff.TileChunks[nid])
			if terrain, ok := diff.terrain[nid]; ok {
				state.String("intGridData", terrain.intGrid)
				state.String("lockedData", terrain.locked)
				if terrain.hasElevation {
					e := state.Block("elevation", "")
					e.String("profile", terrain.profile.String())
					e.String("recipe", terrain.recipe)
					e.String("ownership", terrain.noiseOwned)
				}
			}
		}
		root.Blocks = append(root.Blocks, ln)
	}
	return nil
}

func parseSavedLevels(n *aetext.Node) ([]*VisitedLevelDiff, error) {
	var loaded []*VisitedLevelDiff
	seen := make(map[ids.NodeID]bool)
	for _, b := range n.Blocks {
		if b.Head != "level" {
			continue
		}
		instID, err := ids.ParseNodeID(b.Label)
		if err != nil || instID.IsZero() || seen[instID] {
			return nil, fmt.Errorf("invalid or duplicate saved level instance %q", b.Label)
		}
		seen[instID] = true
		v, ok := b.Field("scene")
		sceneID, err := ids.ParseAssetID(v.Str)
		if !ok || v.Kind != aetext.VAsset || err != nil || sceneID.IsZero() {
			return nil, fmt.Errorf("level %s: invalid saved scene reference", instID)
		}
		diff := NewVisitedLevelDiff(instID, sceneID)
		if v, ok := b.Field("destroyed"); ok {
			if v.Kind != aetext.VList {
				return nil, fmt.Errorf("level %s: expected a list of destroyed nodes", instID)
			}
			for _, item := range v.List {
				nid, err := ids.ParseNodeID(item.Str)
				if item.Kind != aetext.VString || err != nil || nid.IsZero() {
					return nil, fmt.Errorf("level %s: invalid destroyed node %q", instID, item.Str)
				}
				diff.DestroyedNodes = append(diff.DestroyedNodes, nid)
			}
			slices.SortFunc(diff.DestroyedNodes, compareLevelIDs)
			diff.DestroyedNodes = slices.Compact(diff.DestroyedNodes)
		}
		for _, tb := range b.Blocks {
			if tb.Head == "objects" {
				if diff.objectState != "" {
					return nil, fmt.Errorf("duplicate saved objects for level %s", instID)
				}
				if err := persistence.ValidateLevelObjects(tb); err != nil {
					return nil, fmt.Errorf("level %s: %w", instID, err)
				}
				diff.objectState = string(aetext.Write(tb))
			}
			if tb.Head == "node" {
				id, err := ids.ParseNodeID(tb.Label)
				if err != nil {
					return nil, err
				}
				r := save.NewReader(tb, nil)
				diff.NodeTransforms[id] = scene.Transform2D{Position: r.Vec2("position", mathx.Vec2{}), Rotation: float32(r.Float("rotation", 0)), Scale: r.Vec2("scale", mathx.V2(1, 1))}
				if r.Has("enabled") {
					diff.NodeEnabled[id] = r.Bool("enabled", true)
				}
			}
			if tb.Head == "tiles" {
				nid, err := ids.ParseNodeID(tb.Label)
				if err != nil {
					return nil, err
				}
				chunks, ok := tb.Field("chunkData")
				if !ok || chunks.Kind != aetext.VString {
					return nil, fmt.Errorf("level %s tilemap %s: missing chunk data", instID, nid)
				}
				if err := DecodeLayerChunks(&TilemapLayer{}, chunks.Str); err != nil {
					return nil, fmt.Errorf("level %s tilemap %s: %w", instID, nid, err)
				}
				diff.TileChunks[nid] = chunks.Str
				grid, hasGrid := tb.Field("intGridData")
				locks, hasLocks := tb.Field("lockedData")
				if !hasGrid && !hasLocks && tb.Block("elevation", "") == nil {
					continue
				}
				if !hasGrid || !hasLocks || grid.Kind != aetext.VString || locks.Kind != aetext.VString {
					return nil, fmt.Errorf("level %s tilemap %s: incomplete terrain state", instID, nid)
				}
				if _, err := DecodeIntGridChecked(grid.Str); err != nil {
					return nil, fmt.Errorf("level %s tilemap %s: %w", instID, nid, err)
				}
				if _, err := DecodeLockedCellsChecked(locks.Str); err != nil {
					return nil, fmt.Errorf("level %s tilemap %s: %w", instID, nid, err)
				}
				terrain := visitedTerrain{intGrid: grid.Str, locked: locks.Str}
				if e := tb.Block("elevation", ""); e != nil {
					profile, hasProfile := e.Field("profile")
					recipe, hasRecipe := e.Field("recipe")
					owned, hasOwned := e.Field("ownership")
					if !hasProfile || !hasRecipe || !hasOwned || profile.Kind != aetext.VString || recipe.Kind != aetext.VString || owned.Kind != aetext.VString {
						return nil, fmt.Errorf("level %s tilemap %s: incomplete saved elevation", instID, nid)
					}
					profileID, err := ids.ParseAssetID(profile.Str)
					if err != nil {
						return nil, err
					}
					terrain.hasElevation, terrain.profile, terrain.recipe, terrain.noiseOwned = true, profileID, recipe.Str, owned.Str
					if err := terrain.validateElevation(); err != nil {
						return nil, fmt.Errorf("level %s tilemap %s: %w", instID, nid, err)
					}
				}
				diff.terrain[nid] = terrain
			}
		}
		loaded = append(loaded, diff)
	}
	return loaded, nil
}

func (levelSaveSection) ValidateSaved(n *aetext.Node) error {
	_, err := parseSavedLevels(n)
	return err
}

func (levelSaveSection) Load(w *engine.World, rd *save.Reader) error {
	lm := LevelsOf(w)
	if lm == nil {
		return nil
	}
	loaded, err := parseSavedLevels(rd.Node())
	if err != nil {
		return err
	}
	for _, diff := range loaded {
		if active := lm.active[diff.InstanceID]; active != nil && active.SceneAsset != diff.SceneAsset {
			return fmt.Errorf("level %s: saved scene differs from active scene", diff.InstanceID)
		}
	}
	// This section describes all visits in the slot. Discard visits made after its checkpoint only once the whole replacement has been parsed.
	visits := make(map[ids.NodeID]*VisitedLevelDiff, len(loaded))
	for _, diff := range loaded {
		visits[diff.InstanceID] = diff
		if act := lm.active[diff.InstanceID]; act != nil {
			if err := lm.applyVisitedDiff(act, diff); err != nil {
				return err
			}
		}
	}
	lm.visited = visits
	return nil
}

func (levelSaveSection) Migrate(_ *aetext.Node, from, to int) error {
	return fmt.Errorf("unsupported level save version %d (expected %d)", from, to)
}

func validatePortal2D(_ module.ValidateContext, p *Portal2D) []problems.Diagnostic {
	if p.TargetScene.ID.IsZero() {
		return []problems.Diagnostic{{Code: CodeMissingPortal, Severity: problems.Warning, Message: "Portal has no destination scene."}}
	}
	return nil
}

func validateSceneInstance(ctx module.ValidateContext, p *SceneInstance) []problems.Diagnostic {
	if p.InstanceID != "" {
		sameNamespace := func(h scene.NodeHandle) scene.NodeHandle {
			for h = ctx.Scene.Parent(h); !h.IsZero(); h = ctx.Scene.Parent(h) {
				if scene.Has[SceneInstance](ctx.Scene, h) {
					return h
				}
			}
			return scene.NodeHandle{}
		}
		parent := sameNamespace(ctx.Node)
		duplicate := false
		scene.Query1[SceneInstance](ctx.Scene).Each(func(h scene.NodeHandle, other *SceneInstance) {
			if h != ctx.Node && other.InstanceID == p.InstanceID && sameNamespace(h) == parent {
				duplicate = true
			}
		})
		if duplicate {
			return []problems.Diagnostic{{Code: CodeInstanceConflict, Severity: problems.Error, BlocksPlay: true, Message: "Duplicate level placement identity in this scene."}}
		}
	}
	depth := 1
	for h := ctx.Scene.Parent(ctx.Node); !h.IsZero(); h = ctx.Scene.Parent(h) {
		parent, ok := scene.Get[SceneInstance](ctx.Scene, h)
		if !ok {
			continue
		}
		depth++
		if depth > 8 || (!p.Scene.ID.IsZero() && parent.Scene.ID == p.Scene.ID) {
			return []problems.Diagnostic{{Code: CodeLevelCycle, Severity: problems.Error, BlocksPlay: true, Message: "Nested scene repeats an ancestor or exceeds eight levels."}}
		}
	}
	return nil
}

func spawnOwner(sc *scene.Scene, h scene.NodeHandle) scene.NodeHandle {
	for h = sc.Parent(h); !h.IsZero(); h = sc.Parent(h) {
		if _, ok := scene.Get[SceneInstance](sc, h); ok {
			break
		}
		if _, ok := scene.Get[StreamingArea2D](sc, h); ok {
			break
		}
	}
	return h
}

func validateSpawnPoint2D(ctx module.ValidateContext, p *SpawnPoint2D) []problems.Diagnostic {
	if p.SpawnID == "" {
		return nil
	}
	sc := ctx.Scene
	owner := spawnOwner(sc, ctx.Node)
	duplicate := false
	scene.Query1[SpawnPoint2D](sc).Each(func(h scene.NodeHandle, other *SpawnPoint2D) {
		if h != ctx.Node && other.SpawnID == p.SpawnID && spawnOwner(sc, h) == owner {
			duplicate = true
		}
	})
	if duplicate {
		return []problems.Diagnostic{{Code: CodeDupSpawn, Severity: problems.Warning, Message: "Duplicate spawn identity in level: " + p.SpawnID}}
	}
	return nil
}

func validatePolygonMesh(_ module.ValidateContext, polygon *PolygonMesh2D) []problems.Diagnostic {
	if err := polygon.Validate(); err != nil {
		return []problems.Diagnostic{{Code: CodeInvalidGeometry, Severity: problems.Error, BlocksPlay: true,
			Message: err.Error(), Subject: problems.Subject{Field: NamePolygonMesh + ".vertices"}}}
	}
	return nil
}

func validateTilemap(ctx module.ValidateContext, tm *Tilemap2D) []problems.Diagnostic {
	var out []problems.Diagnostic
	w := ctx.Scene.World(ctx.Node)
	if _, ok := w.Inverse(); !ok {
		out = append(out, problems.Diagnostic{
			Code:       CodeInvalidGeometry,
			Severity:   problems.Error,
			Message:    "Tilemap2D node has a singular (non-invertible) transform.",
			BlocksPlay: true,
		})
	}
	if len(tm.TerrainPatterns) != 0 {
		_, err := tm.terrainEdits(false)
		if missing, ok := err.(TerrainMissingDiag); ok {
			out = append(out, problems.Diagnostic{Code: missing.Code, Severity: problems.Warning, Message: missing.Error()})
		}
	}
	res := ctx.Scene.Resolver()
	if res == nil {
		return out
	}
	layer, err := tm.LayerStateChecked()
	if err != nil {
		return out
	}
	docs := make(map[ids.AssetID]*asset.TileSetDoc)
	seen := make(map[TileRef]bool)
	for _, cc := range layer.ChunkCoords(nil) {
		ch := layer.Chunk(cc)
		for i, index := range ch.cells {
			if index == 0 {
				continue
			}
			ref := ch.palette[index-1]
			if seen[ref] {
				continue
			}
			seen[ref] = true
			doc, loaded := docs[ref.Tileset]
			if !loaded {
				doc = loadTileSetDoc(res, ref.Tileset)
				docs[ref.Tileset] = doc
			}
			if doc != nil {
				if tile, _, ok := doc.ResolveTile(ref.Tile); ok {
					if _, ok := tile.Alternative(ref.Alternative); ok {
						continue
					}
				}
			}
			cell := CellFromChunk(cc, i%ChunkSize, i/ChunkSize)
			out = append(out, problems.Diagnostic{Code: CodeMissingTile, Severity: problems.Warning,
				Message: fmt.Sprintf("Cell (%d,%d) refers to unavailable TileSet %s, tile %d, alternative %d.", cell.X, cell.Y, ref.Tileset, ref.Tile, ref.Alternative)})
		}
	}
	return out
}

type tileShapeProvider struct {
	scene *scene.Scene
}

// A shape consumer can retain one convex piece across edits to its owner.
func contourRevision(points []mathx.Vec2) uint64 {
	const prime = 1099511628211
	h := uint64(14695981039346656037)
	for _, p := range points {
		h = (h ^ uint64(math.Float32bits(p.X))) * prime
		h = (h ^ uint64(math.Float32bits(p.Y))) * prime
	}
	return h
}

func (p *tileShapeProvider) Append(node ids.NodeID, key string, dst *shapes2d.Buffer) (err error) {
	if dst == nil {
		return shapes2d.ErrBuffer
	}
	contours, points := len(dst.Contours), len(dst.Points)
	defer func() {
		if err != nil {
			dst.Contours = dst.Contours[:contours]
			dst.Points = dst.Points[:points]
		}
	}()
	if p.scene == nil {
		return shapes2d.ErrClosed
	}
	h := p.scene.Handle(node)
	if !p.scene.IsAlive(h) {
		return shapes2d.ErrMissingNode
	}
	if key != "" {
		return p.appendShape(h, node, key, dst)
	}
	found := false
	for _, name := range [...]string{NamePolygonMesh, NameSplineMesh, NameTilemap} {
		switch err := p.appendShape(h, node, name, dst); err {
		case nil:
			found = true
		case shapes2d.ErrMissingNode, shapes2d.ErrMissingShape:
			continue
		default:
			return err
		}
	}
	if !found {
		return shapes2d.ErrMissingNode
	}
	return nil
}

func (p *tileShapeProvider) appendShape(h scene.NodeHandle, node ids.NodeID, key string, dst *shapes2d.Buffer) error {
	if _, regOK := p.scene.Registry().ByName(NamePolygonMesh); regOK {
		if poly, hasPoly := scene.Get[PolygonMesh2D](p.scene, h); hasPoly && key == NamePolygonMesh {
			if !p.scene.EffectiveEnabled(h) || !poly.GenerateCollision {
				return nil
			}
			pieces, err := poly.CollisionPieces()
			if err != nil {
				return err
			}
			for i, piece := range pieces {
				c := shapes2d.Contour{
					ID:       shapes2d.ID{Node: node, Part: 1<<31 | uint32(i)},
					Owner:    node,
					Key:      NamePolygonMesh,
					Revision: contourRevision(piece),
					Closed:   true,
				}
				if err := dst.Append(c, piece); err != nil {
					return err
				}
			}
			return nil
		}
	}
	if _, regOK := p.scene.Registry().ByName(NameSplineMesh); regOK {
		if spline, hasSpline := scene.Get[SplineMesh2D](p.scene, h); hasSpline && key == NameSplineMesh {
			if !p.scene.EffectiveEnabled(h) || !spline.GenerateCollision {
				return nil
			}
			_, _, pieces, err := spline.BuildSplineStrip()
			if err != nil {
				return err
			}
			for i, piece := range pieces {
				c := shapes2d.Contour{
					ID:       shapes2d.ID{Node: node, Part: 3<<30 | uint32(i)},
					Owner:    node,
					Key:      NameSplineMesh,
					Revision: contourRevision(piece),
					Closed:   true,
				}
				if err := dst.Append(c, piece); err != nil {
					return err
				}
			}
			return nil
		}
	}
	tm, hasTM := scene.Get[Tilemap2D](p.scene, h)
	if !hasTM {
		return shapes2d.ErrMissingNode
	}
	if key != NameTilemap && key != NameTilemapCollider {
		return shapes2d.ErrMissingShape
	}
	if !p.scene.EffectiveEnabled(h) {
		return nil
	}
	collider, hasCollider := scene.Get[TilemapCollider2D](p.scene, h)
	if !hasCollider && key == NameTilemapCollider {
		return shapes2d.ErrMissingShape
	}
	if hasCollider && !collider.Enabled {
		return nil
	}
	layer, err := tm.LayerStateChecked()
	if err != nil {
		return err
	}
	resolveTS := func(id ids.AssetID) *asset.TileSetDoc {
		return loadTileSetDoc(p.scene.Resolver(), id)
	}
	var coords []ChunkCoord
	coords = layer.ChunkCoords(coords)
	part := uint32(1000)
	appendContour := func(points []mathx.Vec2, closed bool) error {
		part++
		return dst.Append(shapes2d.Contour{
			ID:       shapes2d.ID{Node: node, Part: part},
			Owner:    node,
			Key:      NameTilemapCollider,
			Revision: layer.Revision,
			Closed:   closed,
		}, points)
	}
	for _, cc := range coords {
		for _, m := range buildChunkColliders(layer, cc, resolveTS, hasCollider && collider.OneWay) {
			for _, poly := range m.Polygons {
				if err := appendContour(poly, true); err != nil {
					return err
				}
			}
			for _, chain := range m.Chains {
				if err := appendContour(chain, false); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func loadTileSetDoc(res asset.Resolver, id ids.AssetID) *asset.TileSetDoc {
	if res == nil || id.IsZero() {
		return nil
	}
	if dec, ok := res.(asset.Decoder); ok {
		v, err := dec.Decoded(id, "tileset.doc", func() (any, error) {
			src, ok := res.(asset.TileSetSource)
			if !ok {
				return nil, nil
			}
			raw, ok := src.TileSet(id)
			if !ok {
				return nil, nil
			}
			return asset.DecodeTileSet(raw)
		})
		if err == nil {
			doc, _ := v.(*asset.TileSetDoc)
			return doc
		}
	}
	if src, ok := res.(asset.TileSetSource); ok {
		if raw, ok := src.TileSet(id); ok {
			doc, _ := asset.DecodeTileSet(raw)
			return doc
		}
	}
	return nil
}

type resolvedPaletteEntry struct {
	doc        *asset.TileSetDoc
	td         *asset.TileDef
	alt        *asset.TileAlternative
	surface    tileSurface
	valid      bool
	missingRef bool
	anim       bool
}

type extractSystem struct {
	palScratch   []resolvedPaletteEntry
	chunkScratch []ChunkCoord
}

func (e *extractSystem) Run(ctx *engine.Context) {
	r := frame.Of(ctx)
	if r == nil || r.Scene() == nil {
		return
	}
	if g, ok := engine.ServiceOf[*geometryRenderer](ctx.World, geometryRenderService); ok {
		g.extract(r)
	}
	sc, res, st := r.Scene(), r.Resolver(), r.Counters()
	var gameElapsed, fixedElapsed, realElapsed float64
	if ctx.Time != nil {
		gameElapsed = ctx.Time.Span(clock.Game).Elapsed
		fixedElapsed = ctx.Time.Span(clock.Fixed).Elapsed
		realElapsed = ctx.Time.Span(clock.Real).Elapsed
	}

	views := r.Views()
	for vi := range views {
		v := &views[vi]
		if v.Is3D() {
			continue
		}
		b := r.Bucket(vi)
		mask := uint64(v.Layers)
		_, tw, th := r.Target()
		nv := *v
		nv.Normalize(tw, th, r.PixelScale())
		visBounds := nv.VisibleBounds()

		scene.Query1[Tilemap2D](sc).Each(func(h scene.NodeHandle, tm *Tilemap2D) {
			if sc.Layers(h)&mask == 0 || sc.Space(h) != scene.Space2D || sc.Under3D(h) || r.Hidden(h) || tm.Opacity <= 0 {
				return
			}
			layer, err := tm.LayerStateChecked()
			if err != nil {
				return
			}
			if len(layer.chunks) == 0 {
				return
			}
			world := sc.RenderWorld(h)
			invWorld, ok := world.Inverse()
			if !ok {
				return
			}
			var mat *material.Material
			if !tm.Material.IsZero() {
				mat, ok = tm.Material.Material(res)
				if !ok || mat.Shader().Domain != shader.DomainSprite {
					st.MissingAssets++
					return
				}
			}
			tint := tm.Tint
			tint.A *= mathx.Clamp(tm.Opacity, 0, 1)
			primaryDoc := loadTileSetDoc(res, tm.Tileset.ID)

			// Convert the viewport to layer-local space before expanding for overhanging tile art. The diamond projection is affine too.
			localMin := invWorld.Apply(visBounds.Min)
			localMax := localMin
			for _, p := range [...]mathx.Vec2{mathx.V2(visBounds.Max.X, visBounds.Min.Y), visBounds.Max, mathx.V2(visBounds.Min.X, visBounds.Max.Y)} {
				v := invWorld.Apply(p)
				localMin = mathx.V2(min(localMin.X, v.X), min(localMin.Y, v.Y))
				localMax = mathx.V2(max(localMax.X, v.X), max(localMax.Y, v.Y))
			}
			sampler := r.SpriteSampler(tm.Filter)
			padding := tm.OversizeMargin.Add(layer.Grid.CellSize)
			lo, hi := localMin.Sub(padding), localMax.Add(padding)
			corners := [4]mathx.Vec2{lo, mathx.V2(hi.X, lo.Y), hi, mathx.V2(lo.X, hi.Y)}
			var minCX, maxCX, minCY, maxCY int32
			useRange := true
			for i, point := range corners {
				cell, ok := layer.Grid.LocalToCellChecked(point)
				if !ok {
					useRange = false
					break
				}
				cc, _, _ := SplitCell(cell)
				if i == 0 {
					minCX, maxCX, minCY, maxCY = cc.X, cc.X, cc.Y, cc.Y
				} else {
					minCX, maxCX = min(minCX, cc.X), max(maxCX, cc.X)
					minCY, maxCY = min(minCY, cc.Y), max(maxCY, cc.Y)
				}
			}

			drawChunk := func(cc ChunkCoord, ch *Chunk) {
				if ch == nil || ch.IsEmpty() {
					return
				}
				if cap(e.palScratch) < len(ch.palette) {
					e.palScratch = make([]resolvedPaletteEntry, len(ch.palette))
				}
				pal := e.palScratch[:len(ch.palette)]
				for i, ref := range ch.palette {
					tsDoc := primaryDoc
					if !ref.Tileset.IsZero() && ref.Tileset != tm.Tileset.ID {
						tsDoc = loadTileSetDoc(res, ref.Tileset)
					}
					if tsDoc == nil {
						pal[i] = resolvedPaletteEntry{missingRef: true}
						continue
					}
					td, _, ok := tsDoc.ResolveTile(ref.Tile)
					if !ok {
						pal[i] = resolvedPaletteEntry{missingRef: true}
						continue
					}
					alt, ok := td.Alternative(ref.Alternative)
					if !ok {
						pal[i] = resolvedPaletteEntry{missingRef: true}
						continue
					}
					if alt.Sprite.IsZero() {
						pal[i] = resolvedPaletteEntry{}
						continue
					}
					surface, ok := resolveTileSurface(res, alt, mat)
					if !ok {
						pal[i] = resolvedPaletteEntry{}
						continue
					}
					pal[i] = resolvedPaletteEntry{
						doc:     tsDoc,
						td:      td,
						alt:     alt,
						surface: surface,
						valid:   true,
						anim:    len(td.AnimFrames) > 0,
					}
				}

				for ly := range ChunkSize {
					for lx := range ChunkSize {
						idx := ly*ChunkSize + lx
						pIdx := ch.cells[idx]
						if pIdx == 0 || int(pIdx) > len(pal) {
							continue
						}
						pe := pal[pIdx-1]
						cellTint := tint
						if !pe.valid {
							st.MissingAssets++
							if !pe.missingRef || r.Renderer() == nil {
								continue
							}
							pe.surface.albedo = r.Renderer().White()
							pe.alt = &asset.TileAlternative{}
							cellTint = mathx.Color{R: 1, B: 1, A: tint.A}
						}
						cell := CellFromChunk(cc, lx, ly)
						surface := pe.surface
						alt := pe.alt
						if pe.anim {
							el := gameElapsed
							switch pe.td.AnimDomain {
							case asset.TileClockFixed:
								el = fixedElapsed
							case asset.TileClockUnscaled:
								el = realElapsed
							}
							frameTileID := SampleAnimatedTile(pe.td, cell, el)
							if frameTileID != pe.td.ID {
								if ftd, _, fok := pe.doc.ResolveTile(frameTileID); fok && !ftd.Base.Sprite.IsZero() {
									next, ok := resolveTileSurface(res, &ftd.Base, mat)
									if !ok {
										st.MissingAssets++
										continue
									}
									surface = next
									alt = &ftd.Base
								}
							}
						}
						xf := ch.xforms[idx] & TransformMask
						cellMat := xf.drawTransform(world, layer.Grid.CellToLocal(cell), layer.Grid.CellSize, alt.TextureOffset)
						order := int16(tm.Order)
						var z float32
						if tm.Sort == SortDepthY {
							anchor := layer.Grid.CellToLocal(cell)
							anchor.Y += tm.SortOrigin
							order, z = sprite.DepthOrder(tm.Order, world.Apply(anchor).Y, visBounds, nv.ZMin, nv.ZMax)
						}
						draw := sprite.Draw{
							VisibilityLayers: sc.Layers(h),
							Region:           surface.albedo,
							Normal:           surface.normal,
							Emission:         surface.emission,
							Lighting:         surface.lit,
							Material:         surface.material,
							Size:             layer.Grid.CellSize,
							Origin:           alt.Pivot,
							Tint:             cellTint,
							Layer:            int16(tm.Layer),
							Order:            order,
							Z:                z,
							Blend:            tm.Blend,
							Sampler:          sampler,
						}
						draw.SetTransform(cellMat)
						b.Sprites = append(b.Sprites, draw)
						st.Sprites++
					}
				}
			}

			width, height := int64(maxCX)-int64(minCX)+1, int64(maxCY)-int64(minCY)+1
			if useRange && width*height <= int64(len(layer.chunks))*2 {
				for cy := minCY; cy <= maxCY; cy++ {
					for cx := minCX; cx <= maxCX; cx++ {
						cc := ChunkCoord{X: cx, Y: cy}
						drawChunk(cc, layer.chunks[cc])
					}
				}
			} else {
				e.chunkScratch = layer.ChunkCoords(e.chunkScratch)
				for _, cc := range e.chunkScratch {
					if useRange && (cc.X < minCX || cc.X > maxCX || cc.Y < minCY || cc.Y > maxCY) {
						continue
					}
					drawChunk(cc, layer.chunks[cc])
				}
			}
		})
	}
}

func scriptCell(c *bind.Ctx, x, y int64) (CellCoord, bool) {
	if x < math.MinInt32 || x > math.MaxInt32 || y < math.MinInt32 || y > math.MaxInt32 {
		c.Fail("tile coordinates must fit signed 32-bit integers")
		return CellCoord{}, false
	}
	return CellCoord{X: int32(x), Y: int32(y)}, true
}

func installScripts(m *bind.Module) {
	bind.Proc5(m, "SetCell", func(c *bind.Ctx, node scene.NodeHandle, x, y int64, tileID, altID int64) {
		cell, valid := scriptCell(c, x, y)
		if !valid {
			return
		}
		tm, ok := scene.Get[Tilemap2D](c.Scene, node)
		if !ok {
			c.Fail("node has no Tilemap2D component")
			return
		}
		if tileID < 0 || tileID > math.MaxUint32 || altID < 0 || altID > math.MaxUint16 {
			c.Fail("tile ID must fit uint32 and alternative ID must fit uint16")
			return
		}
		l, err := tm.LayerStateChecked()
		if err != nil {
			c.Fail(err.Error())
			return
		}
		ref := TileRef{Tileset: tm.Tileset.ID, Tile: asset.TileID(tileID), Alternative: asset.AlternativeID(altID)}
		if tileID == 0 {
			ref = TileRef{}
		}
		l.SetCell(cell, CellValue{Ref: ref})
		if err := tm.MarkModifiedChecked(); err != nil {
			c.Fail(err.Error())
		}
	}, bind.Doc("Sets a cell in the node's Tilemap2D layer (0 clears the cell)."), bind.Params("node", "x", "y", "tileID", "altID"))

	bind.Func3(m, "GetIntGrid", func(c *bind.Ctx, node scene.NodeHandle, x, y int64) int64 {
		cell, valid := scriptCell(c, x, y)
		if !valid {
			return 0
		}
		tm, ok := scene.Get[Tilemap2D](c.Scene, node)
		if !ok {
			c.Fail("node has no Tilemap2D component")
			return 0
		}
		grid, err := tm.IntGridMapChecked()
		if err != nil {
			c.Fail(err.Error())
			return 0
		}
		return int64(grid[cell])
	}, bind.Doc("Returns the logical IntGrid value at a cell, including generated terrain and local edits."), bind.Params("node", "x", "y"))

	bind.Func3(m, "GetTile", func(c *bind.Ctx, node scene.NodeHandle, x, y int64) int64 {
		cell, valid := scriptCell(c, x, y)
		if !valid {
			return 0
		}
		tm, ok := scene.Get[Tilemap2D](c.Scene, node)
		if !ok {
			c.Fail("node has no Tilemap2D component")
			return 0
		}
		layer, err := tm.LayerStateChecked()
		if err != nil {
			c.Fail(err.Error())
			return 0
		}
		cv := layer.GetCell(cell)
		return int64(cv.Ref.Tile)
	}, bind.Doc("Returns the TileID at cell (x, y), or 0 if empty."), bind.Params("node", "x", "y"))

	bind.Func2(m, "WorldToCell", func(c *bind.Ctx, node scene.NodeHandle, worldPos mathx.Vec2) mathx.Vec2 {
		tm, ok := scene.Get[Tilemap2D](c.Scene, node)
		if !ok {
			c.Fail("node has no Tilemap2D component")
			return mathx.Vec2{}
		}
		cell, ok := tm.GridSpec().WorldToCell(c.Scene.World(node), worldPos)
		if !ok {
			c.Fail("cannot convert world position to tile coordinates")
			return mathx.Vec2{}
		}
		return mathx.V2(float32(cell.X), float32(cell.Y))
	}, bind.Doc("Converts a world position to integer cell coordinates (X, Y)."), bind.Params("node", "worldPos"))

	bind.Func3(m, "CellToWorld", func(c *bind.Ctx, node scene.NodeHandle, x, y int64) mathx.Vec2 {
		cell, valid := scriptCell(c, x, y)
		if !valid {
			return mathx.Vec2{}
		}
		tm, ok := scene.Get[Tilemap2D](c.Scene, node)
		if !ok {
			c.Fail("node has no Tilemap2D component")
			return mathx.Vec2{}
		}
		return tm.GridSpec().CellToWorld(c.Scene.World(node), cell)
	}, bind.Doc("Converts cell coordinates (x, y) to world position."), bind.Params("node", "x", "y"))

	bind.Func4(m, "HasTag", func(c *bind.Ctx, node scene.NodeHandle, x, y int64, tag string) bool {
		cell, valid := scriptCell(c, x, y)
		if !valid {
			return false
		}
		tm, ok := scene.Get[Tilemap2D](c.Scene, node)
		if !ok {
			return false
		}
		layer, err := tm.LayerStateChecked()
		if err != nil {
			c.Fail(err.Error())
			return false
		}
		cv := layer.GetCell(cell)
		if cv.IsEmpty() {
			return false
		}
		tsID := cv.Ref.Tileset
		if tsID.IsZero() {
			tsID = tm.Tileset.ID
		}
		doc := loadTileSetDoc(c.Scene.Resolver(), tsID)
		if doc == nil {
			return false
		}
		td, _, ok := doc.ResolveTile(cv.Ref.Tile)
		if !ok {
			return false
		}
		alt, ok := td.Alternative(cv.Ref.Alternative)
		return ok && slices.Contains(alt.Tags, tag)
	}, bind.Doc("Reports whether the tile at (x, y) carries the given tag."), bind.Params("node", "x", "y", "tag"))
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
	m.pendingPortal = hit
	m.portalQueued = true
	m.portalRequest++
	request := m.portalRequest
	spawn := hit.TargetSpawn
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
		if err := host.LoadScene(targetID); err != nil {
			if eng != nil {
				eng.Log().Log("tiles", log.Error, CodeMissingPortal+" portal destination failed to load", log.F("error", err.Error()))
			}
			return
		}
		// Editor Play replaces its world when switching documents.
		if owner, ok := host.(interface{ World() *engine.World }); ok {
			world = owner.World()
		}
		if carry != nil {
			if next, ok := engine.ServiceOf[localplay.Session](world, localplay.HandoffID); ok {
				carry(next)
			}
		}
		if dest := LevelsOf(world); dest != nil && dest.scene != sc {
			dest.arrivalSpawn = spawn
			dest.startArrivalEffect(*hit)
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

func findPortalTraveler(sc *scene.Scene) (scene.NodeHandle, bool) {
	for _, h := range sc.PreOrder() {
		if !sc.EffectiveEnabled(h) {
			continue
		}
		if sc.Name(h) == "Player" || sc.HasTag(h, "player") {
			return h, true
		}
	}
	return scene.NodeHandle{}, false
}

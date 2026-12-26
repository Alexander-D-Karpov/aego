package tiles

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/format/aetext"

	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

const (
	LevelServiceID       = "tiles.levels"
	MaxSceneDepth        = persistence.MaxLevelDepth
	CodeMissingPortal    = "LVL001"
	CodeLevelCycle       = "LVL002"
	CodeDupSpawn         = "LVL003"
	CodeInstanceConflict = "LVL004"
)

type LoadMode uint8

const (
	LoadEager LoadMode = iota
	LoadOnDemand
	LoadStreamed
)

type LevelState uint8

const (
	LevelUnloaded LevelState = iota
	LevelLoading
	LevelReady
	LevelActive
	LevelFailed
)

type SceneInstance struct {
	Scene      asset.Ref[asset.Scene] `aego:"scene,asset=scene"`
	InstanceID string                 `aego:"instanceID"`
	LoadMode   LoadMode               `aego:"loadMode"`
	KeepLoaded bool                   `aego:"keepLoaded"`
	State      LevelState             `aego:"state,transient,readonly"`
	requested  bool
	retry      bool
}

type Portal2D struct {
	TargetScene    asset.Ref[asset.Scene] `aego:"targetScene,asset=scene"`
	TargetInstance string                 `aego:"targetInstance"`
	TargetSpawn    string                 `aego:"targetSpawn"`
	Transition     string                 `aego:"transition"`
}

type SpawnPoint2D struct {
	SpawnID string `aego:"spawnID"`
}

type StreamingArea2D struct {
	TargetScene    asset.Ref[asset.Scene] `aego:"targetScene,asset=scene"`
	TargetInstance string                 `aego:"targetInstance"`
	Bounds         mathx.Rect             `aego:"bounds"`
	LoadMargin     float32                `aego:"loadMargin,min=0"`
	UnloadMargin   float32                `aego:"unloadMargin,min=0"`
	KeepLoaded     bool                   `aego:"keepLoaded"`
}

// DeriveInstanceNodeID remaps an authored NodeID into a level instance's namespace for distinct IDs and NodeRefs.
func DeriveInstanceNodeID(instanceID, authoredID ids.NodeID) ids.NodeID {
	return ids.DeriveNodeID(instanceID, authoredID)
}

// visitedTerrain retains logical cells and manual overrides together.
type visitedTerrain struct {
	intGrid, locked    string
	hasElevation       bool
	profile            ids.AssetID
	recipe, noiseOwned string
}

func (t visitedTerrain) validateElevation() error {
	if t.recipe != "" {
		if _, err := DecodeElevationRecipe(t.recipe); err != nil {
			return err
		}
	}
	_, err := DecodeIntGridChecked(t.noiseOwned)
	return err
}

// VisitedLevelDiff stores per-instance changes across unloads and savegames.
type VisitedLevelDiff struct {
	InstanceID     ids.NodeID
	SceneAsset     ids.AssetID
	DestroyedNodes []ids.NodeID // Only nodes permanently destroyed while the level was active, never unloaded ones!
	NodeTransforms map[ids.NodeID]scene.Transform2D
	NodeEnabled    map[ids.NodeID]bool
	TileChunks     map[ids.NodeID]string
	objectState    string
	terrain        map[ids.NodeID]visitedTerrain
}

func NewVisitedLevelDiff(instanceID ids.NodeID, sceneAsset ids.AssetID) *VisitedLevelDiff {
	return &VisitedLevelDiff{
		InstanceID:     instanceID,
		SceneAsset:     sceneAsset,
		NodeTransforms: map[ids.NodeID]scene.Transform2D{},
		NodeEnabled:    map[ids.NodeID]bool{},
		TileChunks:     map[ids.NodeID]string{},
		terrain:        map[ids.NodeID]visitedTerrain{},
	}
}

type ActiveLevelInstance struct {
	InstanceID    ids.NodeID
	SceneAsset    ids.AssetID
	RootHandle    scene.NodeHandle
	AuthoredNodes map[ids.NodeID]ids.NodeID // RuntimeNodeID -> AuthoredNodeID
	Unloaded      bool
}

type asyncPrepJob struct {
	cancel     context.CancelFunc
	generation uint64
	instanceID ids.NodeID
	sceneAsset ids.AssetID
	targetTick uint64
	parent     scene.NodeHandle
	transform  scene.Transform2D
	rawBytes   []byte
	prepared   *sceneio.PreparedScene
	ready      bool
	cancelled  bool
	err        error
}

func (j *asyncPrepJob) stopPreparation() {
	if j != nil && j.cancel != nil {
		j.cancel()
		j.cancel = nil
	}
}

// LevelManager coordinates loading, fixed-tick activation, simulation barriers, persistence and rewind guards.
type LevelManager struct {
	neighbors             []NeighborAgent
	neighborhood          agentNeighborhood
	agentNodes            []scene.NodeHandle
	agentBudget           agentQueryBudget
	fadeUntil             float64
	portalCooldown        int
	arrivalSpawn          string
	portalRequest         uint64
	pendingPortal         *Portal2D
	pendingPlacement      ids.NodeID
	portalQueued          bool
	grids                 map[ids.NodeID]*PlacedTileNavigation
	meshes                map[meshProfileKey]*authoredMesh
	meshHash              *rewind.Hasher
	navFrame, navRevision uint64
	regions               map[ids.NodeID]*streamRegion
	placements            map[ids.NodeID]*streamRegion
	placementNames        map[placementName]ids.NodeID
	wantedPlacements      map[ids.NodeID]bool
	placementOwners       []ids.NodeID
	targets               []mathx.Vec2
	areaOwners            []ids.NodeID
	// pendingMu protects requests shared with preparation workers. Scene changes stay on the world thread.
	pendingMu   sync.Mutex
	barrierHeld bool
	resumeReads []ids.NodeID
	world       *engine.World
	scene       *scene.Scene
	generation  uint64
	active      map[ids.NodeID]*ActiveLevelInstance
	visited     map[ids.NodeID]*VisitedLevelDiff
	pending     map[ids.NodeID]*asyncPrepJob
}

func NewLevelManager(w *engine.World, s *scene.Scene) *LevelManager {
	return &LevelManager{
		world:          w,
		portalCooldown: 30,
		scene:          s,
		generation:     1,
		active:         map[ids.NodeID]*ActiveLevelInstance{},
		visited:        map[ids.NodeID]*VisitedLevelDiff{},
		pending:        map[ids.NodeID]*asyncPrepJob{},
	}
}

func (m *LevelManager) Generation() uint64 {
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	return m.generation
}

// BumpGeneration invalidates in-flight async callbacks after Cancel, Seek, Restore or Restart.
func (m *LevelManager) BumpGeneration() {
	m.portalRequest++
	m.portalQueued = false
	m.pendingPortal = nil
	m.pendingPlacement = ids.NodeID{}
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	m.generation++
	for _, job := range m.pending {
		job.stopPreparation()
	}
	clear(m.pending)
	m.updateBarrierLocked(true)
}

func (m *LevelManager) IsAuthoredNode(id ids.NodeID) (ids.NodeID, bool) {
	for instID, act := range m.active {
		if _, ok := act.AuthoredNodes[id]; ok {
			return instID, true
		}
	}
	return ids.NodeID{}, false
}

// RequestAsyncLoad queues level preparation due at activationTick and returns its generation token.
func (m *LevelManager) RequestAsyncLoad(instanceID ids.NodeID, sceneAsset ids.AssetID, parent scene.NodeHandle, pose scene.Transform2D, activationTick uint64) uint64 {
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	if instanceID.IsZero() {
		instanceID = ids.NewNodeID()
	}
	if job := m.pending[instanceID]; job != nil && !job.cancelled && job.sceneAsset == sceneAsset &&
		job.parent == parent && job.transform == pose && job.targetTick == activationTick {
		return job.generation
	}
	m.generation++
	gen := m.generation
	m.pending[instanceID].stopPreparation()
	job := &asyncPrepJob{
		generation: gen,
		instanceID: instanceID,
		sceneAsset: sceneAsset,
		targetTick: activationTick,
		parent:     parent,
		transform:  pose,
	}
	m.pending[instanceID] = job
	if m.barrierHeld {
		m.updateBarrierLocked(true)
	}
	return gen
}

// DeliverPreparedBytes copies the first completion for the current request. Workers never mutate the world.
func (m *LevelManager) DeliverPreparedBytes(instanceID ids.NodeID, gen uint64, raw []byte, err error) bool {
	m.pendingMu.Lock()
	job := m.pending[instanceID]
	valid := job != nil && job.generation == gen && !job.ready && job.err == nil && job.cancel == nil
	var ctx context.Context
	if valid {
		ctx, job.cancel = context.WithCancel(context.Background())
	}
	m.pendingMu.Unlock()
	if !valid {
		return false
	}
	// Own the input before parsing. The snapshot retains bytes for pending I/O.
	data := slices.Clone(raw)
	var prepared *sceneio.PreparedScene
	if err == nil && data != nil {
		prepared, err = prepareLevelScene(ctx, data)
	}
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	if m.pending[instanceID] != job || job.ready || job.err != nil {
		return false
	}
	job.stopPreparation()
	job.rawBytes = data
	job.prepared = prepared
	job.err = err
	job.ready = err == nil
	return true
}

func (m *LevelManager) CancelLoad(instanceID ids.NodeID) {
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	if job, ok := m.pending[instanceID]; ok {
		job.stopPreparation()
		job.cancelled = true
		delete(m.pending, instanceID)
	}
	m.updateBarrierLocked(true)
}

func (m *LevelManager) updateBarrierLocked(nextTick bool) {
	if m.world == nil || m.world.Time == nil {
		return
	}
	curTick := m.world.Time.Tick()
	if nextTick {
		curTick++
	}
	needBarrier := false
	for _, job := range m.pending {
		if !job.cancelled && !job.ready && job.err == nil && curTick >= job.targetTick {
			needBarrier = true
			break
		}
	}
	if needBarrier && !m.world.Time.Barrier() {
		m.world.Time.SetBarrier(true)
		m.barrierHeld = true
	} else if !needBarrier && m.barrierHeld {
		m.world.Time.SetBarrier(false)
		m.barrierHeld = false
	}
}

// StepFixed barriers on late jobs and commits ready levels in deterministic InstanceID order at the fixed tick.
func (m *LevelManager) StepFixed() error {
	jobs := m.dueJobs()
	var failures []error
	for _, job := range jobs {
		err := job.err
		if err == nil {
			if job.prepared != nil {
				_, err = m.activatePrepared(job.instanceID, job.sceneAsset, job.prepared, job.parent, job.transform)
			} else {
				_, err = m.ActivateLevelInstance(job.instanceID, job.sceneAsset, job.rawBytes, job.parent, job.transform)
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("level %s: %w", job.instanceID.String(), err))
		}
	}
	return errors.Join(failures...)
}

func (m *LevelManager) dueJobs() []*asyncPrepJob {
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	m.updateBarrierLocked(false)
	var tick uint64
	if m.world != nil && m.world.Time != nil {
		if m.world.Time.Barrier() {
			return nil
		}
		tick = m.world.Time.Tick()
	}
	var jobs []*asyncPrepJob
	for id, job := range m.pending {
		if tick >= job.targetTick && (job.ready || job.err != nil) {
			jobs = append(jobs, job)
			delete(m.pending, id)
		}
	}
	slices.SortFunc(jobs, func(a, b *asyncPrepJob) int {
		return compareLevelIDs(a.instanceID, b.instanceID)
	})
	return jobs
}

// ActivateLevelInstance mounts a prepared scene under a namespace-isolated root and restores its VisitedLevelDiff.
func (m *LevelManager) ActivateLevelInstance(instanceID ids.NodeID, sceneAsset ids.AssetID, src []byte, parent scene.NodeHandle, pose scene.Transform2D) (scene.NodeHandle, error) {
	if m.scene == nil {
		return scene.NodeHandle{}, errors.New("level manager has no scene")
	}
	if instanceID.IsZero() {
		instanceID = ids.NewNodeID()
	}
	if src == nil && m.scene.Resolver() != nil {
		var ok bool
		src, ok = m.scene.Resolver().Scene(sceneAsset)
		if !ok {
			return scene.NodeHandle{}, errors.New("scene asset is not available in resolver")
		}
	}
	p, err := prepareLevelScene(context.Background(), src)
	if err != nil {
		return scene.NodeHandle{}, err
	}
	return m.activatePrepared(instanceID, sceneAsset, p, parent, pose)
}

func (m *LevelManager) activatePrepared(instanceID ids.NodeID, sceneAsset ids.AssetID, p *sceneio.PreparedScene, parent scene.NodeHandle, pose scene.Transform2D) (scene.NodeHandle, error) {
	if m.scene == nil {
		return scene.NodeHandle{}, errors.New("level manager has no scene")
	}
	if diff := m.visited[instanceID]; diff != nil && diff.SceneAsset != sceneAsset {
		return scene.NodeHandle{}, errors.New("level instance ID belongs to a different visited scene")
	}
	if !m.scene.Handle(instanceID).IsZero() {
		return scene.NodeHandle{}, errors.New("level instance ID already exists in the destination scene")
	}
	if parent.IsZero() {
		parent = m.scene.Root()
	}
	instRoot := m.scene.CreateWithID(parent, "Level_"+instanceID.Short(), instanceID)
	if instRoot.IsZero() {
		return scene.NodeHandle{}, errors.New("level instance parent is unavailable")
	}
	m.scene.SetLocal(instRoot, pose)
	_, report, err := p.LoadInto(m.scene, instRoot, sceneio.LoadOptions{Namespace: instanceID})
	if err != nil {
		m.scene.Destroy(instRoot)
		m.scene.Flush()
		return scene.NodeHandle{}, err
	}

	act := &ActiveLevelInstance{
		InstanceID:    instanceID,
		SceneAsset:    sceneAsset,
		RootHandle:    instRoot,
		AuthoredNodes: report.AuthoredIDs,
	}
	m.active[instanceID] = act

	// Apply previously saved visited-level state.
	if diff, ok := m.visited[instanceID]; ok {
		if err := m.applyVisitedDiff(act, diff); err != nil {
			delete(m.active, instanceID)
			m.scene.Destroy(instRoot)
			m.scene.Flush()
			return scene.NodeHandle{}, err
		}
	}
	return instRoot, nil
}

// UnloadLevelInstance saves modifications and removes the runtime subtree without marking authored nodes destroyed.
func (m *LevelManager) UnloadLevelInstance(instanceID ids.NodeID) bool {
	act, ok := m.active[instanceID]
	if !ok || act.Unloaded {
		return false
	}
	inside := func(h scene.NodeHandle) bool {
		for ; !h.IsZero(); h = m.scene.Parent(h) {
			if h == act.RootHandle {
				return true
			}
		}
		return false
	}
	// Destroying the parent also destroys nested instance roots. Capture the entire subtree before any node disappears or any visit is published.
	diffs := make(map[ids.NodeID]*VisitedLevelDiff)
	for _, id := range slices.SortedFunc(maps.Keys(m.active), compareLevelIDs) {
		instance := m.active[id]
		if instance != act && !inside(instance.RootHandle) {
			continue
		}
		diff, err := m.captureVisitedDiff(instance, true)
		if err != nil {
			return false
		}
		diffs[id] = diff
	}
	for id, diff := range diffs {
		m.visited[id] = diff
		m.active[id].Unloaded = true
		delete(m.active, id)
	}
	for owner, region := range m.regions {
		if diffs[region.instance] != nil || inside(m.scene.Handle(owner)) {
			delete(m.regions, owner)
		}
	}
	for owner, region := range m.placements {
		if diffs[region.instance] != nil || inside(m.scene.Handle(owner)) {
			delete(m.placements, owner)
		}
	}
	m.pendingMu.Lock()
	for id, job := range m.pending {
		if inside(job.parent) {
			job.stopPreparation()
			job.cancelled = true
			delete(m.pending, id)
		}
	}
	m.updateBarrierLocked(true)
	m.pendingMu.Unlock()
	if m.scene.IsAlive(act.RootHandle) {
		m.scene.Destroy(act.RootHandle)
		m.scene.Flush()
	}
	return true
}

// LevelOwner follows the placement hierarchy so nested levels own their own objects.
func (m *LevelManager) LevelOwner(node scene.NodeHandle) ids.NodeID {
	for h := node; !h.IsZero(); h = m.scene.Parent(h) {
		id := m.scene.ID(h)
		if a := m.active[id]; a != nil && h == a.RootHandle {
			return id
		}
	}
	return ids.NodeID{}
}

func (m *LevelManager) captureVisitedDiff(act *ActiveLevelInstance, unloading bool) (*VisitedLevelDiff, error) {
	diff := NewVisitedLevelDiff(act.InstanceID, act.SceneAsset)
	for runtimeID, authoredID := range act.AuthoredNodes {
		h := m.scene.Handle(runtimeID)
		if h.IsZero() || !m.scene.IsAlive(h) {
			// Node was destroyed while the level was active!
			diff.DestroyedNodes = append(diff.DestroyedNodes, authoredID)
			continue
		}
		diff.NodeTransforms[authoredID] = m.scene.Local(h)
		diff.NodeEnabled[authoredID] = m.scene.Enabled(h)
		if tm, ok := scene.Get[Tilemap2D](m.scene, h); ok {
			if err := tm.SyncEncodedChecked(); err != nil {
				return nil, fmt.Errorf("capture tilemap %s in level %s: %w", authoredID, act.InstanceID, err)
			}
			terrain := visitedTerrain{intGrid: tm.IntGridData, locked: tm.LockedData, hasElevation: true, profile: tm.NoiseProfile.ID, recipe: tm.NoiseRecipe, noiseOwned: tm.NoiseBakeData}
			if err := terrain.validateElevation(); err != nil {
				return nil, fmt.Errorf("capture elevation in tilemap %s: %w", authoredID, err)
			}
			diff.terrain[authoredID] = terrain
			diff.TileChunks[authoredID] = tm.ChunkData
		}
	}
	if objects, ok := engine.ServiceOf[persistence.LevelObjects](m.world, persistence.ServiceID); ok {
		n, err := objects.CaptureLevelObjects(act.InstanceID, slices.SortedFunc(maps.Keys(act.AuthoredNodes), compareLevelIDs), unloading)
		if err != nil {
			return nil, err
		}
		if n != nil && len(n.Blocks) > 0 {
			diff.objectState = string(aetext.Write(n))
		}
	}
	slices.SortFunc(diff.DestroyedNodes, compareLevelIDs)
	return diff, nil
}

func (m *LevelManager) applyVisitedDiff(act *ActiveLevelInstance, diff *VisitedLevelDiff) error {
	if diff == nil {
		return nil
	}
	if diff.objectState != "" {
		objects, ok := engine.ServiceOf[persistence.LevelObjects](m.world, persistence.ServiceID)
		if !ok {
			return fmt.Errorf("level %s requires saved object restoration", act.InstanceID)
		}
		n, err := aetext.Parse([]byte(diff.objectState), "visited objects")
		if err != nil {
			return err
		}
		if err := objects.RestoreLevelObjects(act.InstanceID, n); err != nil {
			return err
		}
	}

	for _, authoredID := range diff.DestroyedNodes {
		runtimeID := DeriveInstanceNodeID(act.InstanceID, authoredID)
		if h := m.scene.Handle(runtimeID); !h.IsZero() && m.scene.IsAlive(h) {
			m.scene.Destroy(h)
		}
	}
	m.scene.Flush()
	for authoredID, tr := range diff.NodeTransforms {
		runtimeID := DeriveInstanceNodeID(act.InstanceID, authoredID)
		if h := m.scene.Handle(runtimeID); !h.IsZero() && m.scene.IsAlive(h) {
			m.scene.SetLocal(h, tr)
		}
	}
	for authoredID, en := range diff.NodeEnabled {
		runtimeID := DeriveInstanceNodeID(act.InstanceID, authoredID)
		if h := m.scene.Handle(runtimeID); !h.IsZero() && m.scene.IsAlive(h) {
			m.scene.SetEnabled(h, en)
		}
	}
	for authoredID, chunks := range diff.TileChunks {
		runtimeID := DeriveInstanceNodeID(act.InstanceID, authoredID)
		if h := m.scene.Handle(runtimeID); !h.IsZero() && m.scene.IsAlive(h) {
			if tm, ok := scene.Get[Tilemap2D](m.scene, h); ok {
				if terrain, ok := diff.terrain[authoredID]; ok {
					tm.IntGridData, tm.LockedData = terrain.intGrid, terrain.locked
					if terrain.hasElevation {
						tm.NoiseProfile.ID, tm.NoiseRecipe, tm.NoiseBakeData = terrain.profile, terrain.recipe, terrain.noiseOwned
					}
					tm.intGrid = cellDataCache[int32]{}
					tm.lockedCells = cellDataCache[bool]{}
				}
				tm.ChunkData = chunks
				tm.runtimeLayer = nil
				_ = tm.LayerState()
			}
		}
	}
	return nil
}

func (m *LevelManager) VisitedDiff(instanceID ids.NodeID) (*VisitedLevelDiff, bool) {
	d, err := m.visitedDiffChecked(instanceID)
	return d, d != nil && err == nil
}

func (m *LevelManager) visitedDiffChecked(instanceID ids.NodeID) (*VisitedLevelDiff, error) {
	if act := m.active[instanceID]; act != nil {
		return m.captureVisitedDiff(act, false)
	}
	return m.visited[instanceID], nil
}

// IsTemporarilyUnloaded reports whether runtimeNodeID belongs to an unloaded visited level and was not permanently destroyed.
func (m *LevelManager) IsTemporarilyUnloaded(runtimeNodeID ids.NodeID) bool {
	for instID, diff := range m.visited {
		if _, active := m.active[instID]; active {
			continue
		}
		for authoredID := range diff.NodeTransforms {
			if DeriveInstanceNodeID(instID, authoredID) == runtimeNodeID {
				return true
			}
		}
	}
	return false
}

func compareLevelIDs(a, b ids.NodeID) int {
	if order := cmp.Compare(a.Hi, b.Hi); order != 0 {
		return order
	}
	return cmp.Compare(a.Lo, b.Lo)
}

// ProbeCounters reports streaming state to the runtime profiler on the world thread.
func (m *LevelManager) ProbeCounters(out map[string]uint64) {
	out["tiles.levels.active"] = uint64(len(m.active))
	out["tiles.levels.visited"] = uint64(len(m.visited))
	m.pendingMu.Lock()
	out["tiles.levels.pending"] = uint64(len(m.pending))
	m.pendingMu.Unlock()
}

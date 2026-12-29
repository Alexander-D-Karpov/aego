package persistence

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/vm"
)

const (
	ServiceID = "save.service"
	HostID    = "save.host"
	StoreID   = "save.store"
	ScriptsID = "script.persist"
	SpawnerID = "spawn.service"
)

type Host interface {
	SceneID() ids.AssetID
	LoadScene(scene ids.AssetID) error
}

// SaveRecovery lets the host explain why a slot needs another game build.
type SaveRecovery interface {
	SaveUnavailable()
}

// SavePackages checks scene availability before a load or an overwrite, including on the save worker.
type SavePackages interface {
	CheckSaveScene(ids.AssetID) error
}

// PortalHost records the destination setup with the scene transition for editor replay.
type PortalHost interface {
	LoadPortal(ids.AssetID, func(*engine.World)) error
}

// PortalMusic holds the active loop across synchronous world replacement.
type PortalMusic interface {
	HoldPortalMusic() func(destination *engine.World)
}

const PortalMusicID = "portal.music"

type Section interface {
	Version() int
	Save(w *engine.World, out *save.Writer) error
	Load(w *engine.World, in *save.Reader) error
	Migrate(n *aetext.Node, from, to int) error
}

// SectionValidator checks decoded, migrated data before a host replaces its active scene.
type SectionValidator interface {
	ValidateSaved(*aetext.Node) error
}

// SectionPreflight verifies world resources before loading a replacement scene.
type SectionPreflight interface {
	CheckResources(*engine.World, *aetext.Node, []aetext.Field) error
}

// AbsentSection handles older saves made before an optional module was installed.
type AbsentSection interface {
	LoadAbsent(*engine.World)
}

type ScriptValue struct {
	Script string
	Field  string
	Kind   abi.Kind
	Value  vm.Value
	Text   string
}

type Scripts interface {
	Prepare()
	Persisted(node scene.NodeHandle, dst []ScriptValue) []ScriptValue
	RestoreField(node scene.NodeHandle, v ScriptValue) bool
}

type Spawner interface {
	EachSpawned(fn func(root scene.NodeHandle, prefab ids.AssetID, pid ids.NodeID))
	PersistentID(h scene.NodeHandle) (ids.NodeID, bool)
	ByPersistentID(pid ids.NodeID) (scene.NodeHandle, bool)
	SpawnAs(prefab ids.AssetID, parent scene.NodeHandle, pos mathx.Vec2, rot float32, pid ids.NodeID) (scene.NodeHandle, error)
	Counter() uint64
	SetCounter(n uint64)
}

type Service interface {
	Save(slot string) error
	Load(slot string) error
	Checkpoint() error
	SetAutosave(seconds float64)
}

// Flusher runs queued saves and loads now, for a host that holds the world without ticking it.
type Flusher interface {
	Flush()
}

// MaxLevelDepth also bounds the number of activation ticks needed to restore nested owners.
const MaxLevelDepth = 8

// LevelOwnership identifies the innermost loaded scene instance owning a node.
type LevelOwnership interface {
	LevelOwner(scene.NodeHandle) ids.NodeID
}

// LevelObjects retains persistent authored fields and gameplay-spawned prefab instances while their level is unloaded.
type LevelObjects interface {
	CaptureLevelObjects(level ids.NodeID, authored []ids.NodeID, unloading bool) (*aetext.Node, error)
	RestoreLevelObjects(level ids.NodeID, saved *aetext.Node) error
}

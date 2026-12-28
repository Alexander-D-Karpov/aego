package pipeline

import (
	"context"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/vfs"
)

type Produced struct {
	Kind asset.ArtifactKind
	Name string
	Data []byte
}

// SubResult is a sub-asset an import produces next to its main entry, such as a cell of a sliced sheet (D339).
type SubResult struct {
	ID        ids.AssetID
	Name      string
	Kind      asset.ArtifactKind
	Artifacts []Produced
	Deps      []ids.AssetID
}

type Result struct {
	Subs        []SubResult
	Kind        asset.ArtifactKind
	Artifacts   []Produced
	Deps        []ids.AssetID
	Group       string
	Raw         *texture.Data
	RawFilter   int
	RawSemantic asset.TextureSemantic
	RawPivot    [2]float32
	RawHasPivot bool
	RawNormal   ids.AssetID
	RawEmission ids.AssetID
	Source      []byte
	Error       error
}

type ImportContext struct {
	ID     ids.AssetID
	Path   string
	Source []byte
	Meta   *Meta
	Log    *log.ChannelLogger
	Lookup func(path string) (ids.AssetID, bool)
	Read   func(path string) ([]byte, error)
	// Source returns a source path for a stable ID, including sub-assets as sheet.png#frame. It never searches by a derived file name at runtime.
	SourcePath func(id ids.AssetID) (string, bool)
}

type Importer interface {
	ID() string
	Version() int
	Extensions() []string
	Defaults() Settings
	Import(ctx *ImportContext) (*Result, error)
}

// ImportErrorCode returns the importer's registered diagnostic, if available.
func ImportErrorCode(imp Importer) string {
	if c, ok := imp.(interface{ ImportErrorCode() string }); ok {
		return c.ImportErrorCode()
	}
	return ""
}

// SourceEditLimiter lets a trusted registered importer request a specific bound for guarded source transactions.
type SourceEditLimiter interface {
	SourceEditLimit() int64
}

// CacheSalter adds artifact-less inputs (e.g. embedded includes and validator version) before cache lookup; errors must not reuse older successful artifacts.
type CacheSalter interface {
	CacheSalt(ctx *ImportContext) ([]byte, error)
}

// SourceDependencies marks importers that use referenced IDs only or cover all external inputs in CacheSalt.
type SourceDependencies interface {
	SourceDependencies() bool
}

type SourceDependencySalter interface {
	CacheSalter
	SourceDependencies
}

// MetadataResolver resolves authoring conveniences to stable references before computing the import key, returning cloned settings only when an update is needed.
type MetadataResolver interface {
	ResolveMetadata(ctx *ImportContext) (Settings, error)
}

// GuardedMetadataPreviewer renders immutable source/metadata without the pipeline lock or callbacks; callers guard async revisions, not import or persistence.
type GuardedMetadataPreviewer interface {
	GuardedMetadataCandidate(path string, metadata []byte) (bool, error)
	PreviewGuardedMetadata(ctx context.Context, input *ImportContext, metadata []byte) (*Result, error)
}

type GroupMember struct {
	ID       ids.AssetID
	Name     string
	Path     string
	Settings Settings
	Result   *Result
}

type GroupContext struct {
	Group    string
	PageID   ids.AssetID
	Log      *log.ChannelLogger
	Previous func(name string) ([]byte, bool)
}

type GroupImporter interface {
	Importer
	GroupVersion() int
	Finalize(ctx *GroupContext, members []GroupMember) (map[ids.AssetID]*Result, []Produced, error)
}

type ImporterRegistry struct {
	byID  map[string]Importer
	byExt map[string]Importer
	order []Importer
}

func NewImporterRegistry() *ImporterRegistry {
	return &ImporterRegistry{
		byID:  map[string]Importer{},
		byExt: map[string]Importer{},
	}
}

func (r *ImporterRegistry) Register(imp Importer) error {
	id := imp.ID()
	if id == "" {
		return errs.New(errs.AssetBadImporter, "importer needs an id")
	}
	if _, dup := r.byID[id]; dup {
		return errs.New(errs.AssetBadImporter, "importer id is already registered", log.F("importer", id))
	}
	for _, ext := range imp.Extensions() {
		ext = strings.ToLower(ext)
		if other, dup := r.byExt[ext]; dup {
			return errs.New(errs.AssetBadImporter, "extension is already claimed",
				log.F("ext", ext), log.F("importer", id), log.F("other", other.ID()))
		}
		r.byExt[ext] = imp
	}
	r.byID[id] = imp
	r.order = append(r.order, imp)
	return nil
}

func (r *ImporterRegistry) ByID(id string) (Importer, bool) {
	imp, ok := r.byID[id]
	return imp, ok
}

func (r *ImporterRegistry) ForPath(path string) (Importer, bool) {
	imp, ok := r.byExt[strings.ToLower(filepath.Ext(path))]
	return imp, ok
}

func (r *ImporterRegistry) Each(fn func(Importer)) {
	for _, imp := range r.order {
		fn(imp)
	}
}

var _ = vfs.Mount{}

type DevEnv struct {
	Workspace any
}

// PrefabCall identifies a host lookup with name, directory and fallback arguments.
type PrefabCall struct{ Module, Function string }

const PrefabCallKind = "asset.prefabCall"

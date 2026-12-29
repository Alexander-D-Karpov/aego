package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/engine/res"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/vfs"
)

const PipelineVersion = 1

const ServiceID = "asset.pipeline"

type Batch struct {
	Imported  []asset.Entry
	Failed    map[ids.AssetID]error
	Removed   []ids.AssetID
	Retry     []ids.AssetID
	published map[ids.AssetID]*asset.Entry
}

func (b *Batch) Empty() bool {
	return len(b.Imported) == 0 && len(b.Failed) == 0 && len(b.Removed) == 0
}

type subRef struct {
	id   ids.AssetID
	name string
}

type record struct {
	subs                     []subRef
	id                       ids.AssetID
	path                     string
	meta                     *Meta
	metaHash                 [sha256.Size]byte
	metaPresent, metaTracked bool
	importer                 Importer
	key                      string
	sourceSize               int64
	group                    string
	deps                     []ids.AssetID
	err                      string
	derived                  bool
	dup                      string
}

type Pipeline struct {
	diagnostics *stats.Diagnostics
	// Paths belong to the opened pipeline, not to the mutable Project value that Project Settings can replace while preview workers are running.
	root         string
	rootInfo     os.FileInfo
	cacheDir     string
	imps         *ImporterRegistry
	log          *log.ChannelLogger
	watcher      Watcher
	index        *asset.Index
	dependencies dependencyJournal
	artifacts    vfs.FS
	byID         map[ids.AssetID]*record
	byPath       map[string]*record
	subs         map[ids.AssetID]*record
	groups       map[string][]ids.AssetID
	groupKey     map[string]string
	groupResults map[string]map[ids.AssetID]*Result
	pages        map[string]ids.AssetID
	stale        map[string]bool
	roots        []string
	mode         MetaMode
	shared       bool
	unlock       func()
	files        map[string]bool
	metas        map[string]bool
	issues       []MetaIssue
	invalidMeta  []MetaIssue
	issueRev     uint64
	mu           sync.RWMutex
	pmu          sync.Mutex
	rev          uint64
	graves       []Grave
	gravesDirty  bool
	// Non-nil only while ApplySources holds mu. Resolver writes must be chained from these exact sidecar bytes and update them after publication.
	sourceTransactionMetas         map[string][]byte
	sourceTransactionReadOnlyMetas map[string]bool
	sourceJournal                  *sourceJournal
	sourceJournalRoot              *os.Root
	// A synchronous seam for testing sidecars appearing during a scan.
	metadataCreateCheckpoint func(rel string)
	// A synchronous seam for deterministic interruption tests; nil in normal use.
	sourceTransactionCheckpoint func(stage, rel string)
}

func newPipeline(root string, imps *ImporterRegistry, lg *log.Logger) *Pipeline {
	if lg == nil {
		lg = log.Nop()
	}
	p := &project.Project{Root: root}
	return &Pipeline{
		root:         root,
		cacheDir:     p.CacheDir(),
		imps:         imps,
		log:          lg.With(log.Asset),
		watcher:      PollWatcher{},
		index:        asset.NewIndex(),
		byID:         map[ids.AssetID]*record{},
		byPath:       map[string]*record{},
		subs:         map[ids.AssetID]*record{},
		groups:       map[string][]ids.AssetID{},
		groupKey:     map[string]string{},
		groupResults: map[string]map[ids.AssetID]*Result{},
		pages:        map[string]ids.AssetID{},
		stale:        map[string]bool{},
		files:        map[string]bool{},
		metas:        map[string]bool{},
		roots:        []string{p.AssetsDir(), p.ScenesDir(), p.ScriptsDir(), p.PrefabsDir()},
	}
}

// Option changes how Open treats the project.
type Option func(*options)

type options struct {
	expectShared bool
	diagnostics  *stats.Diagnostics
}

func WithDiagnostics(d *stats.Diagnostics) Option { return func(o *options) { o.diagnostics = d } }

// ExpectShared is for a process the editor starts on its own project: the editor holding the index is normal there, so it is not a warning.
func ExpectShared() Option { return func(o *options) { o.expectShared = true } }

func Open(p *project.Project, imps *ImporterRegistry, lg *log.Logger, opts ...Option) (*Pipeline, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if p == nil {
		return nil, errs.New(errs.AssetNoProject, "pipeline needs a project")
	}
	if err := project.CheckUpgrade(p.Root); err != nil {
		return nil, err
	}
	cacheDir := p.CacheDir()
	if err := os.MkdirAll(filepath.Join(cacheDir, "artifacts"), 0o755); err != nil {
		return nil, errs.Wrap(err, errs.VFSIO, "cannot create the artifact cache")
	}
	files, err := vfs.New(vfs.Mount{Scheme: "cache", Root: cacheDir})
	if err != nil {
		return nil, err
	}
	pl := newPipeline(p.Root, imps, lg)
	pl.artifacts = files
	pl.diagnostics = o.diagnostics
	rootInfo, err := os.Stat(pl.root)
	if err != nil {
		return nil, errs.Wrap(err, errs.VFSIO, "cannot identify project root")
	}
	if !rootInfo.IsDir() {
		return nil, errs.New(errs.VFSBadPath, "project root is not a directory")
	}
	pl.rootInfo = rootInfo
	unlock, owner := acquireIndexLock(cacheDir)
	pl.unlock = unlock
	if !owner {
		pl.shared, pl.mode = true, MetaReadOnly
		say := pl.log.Warn
		if o.expectShared {
			say = pl.log.Debug
		}
		say("another process holds the asset index, .meta files and the index are read-only here", log.F("lock", filepath.Join(cacheDir, indexLock)))
	}
	if err := project.CheckUpgrade(pl.root); err != nil {
		unlock()
		return nil, err
	}
	if pending, err := sourceJournalPresent(pl.root); err != nil {
		unlock()
		return nil, err
	} else if pending {
		unlock()
		return nil, sourceRecoveryRequired()
	}
	if data, err := os.ReadFile(pl.indexPath()); err == nil {
		if idx, err := asset.ReadIndex(data, "index.aetext"); err == nil {
			pl.index = idx
		} else {
			pl.log.Warn("asset index is unreadable, rebuilding", log.F("err", err.Error()))
		}
	}
	pl.loadGraves()
	return pl, nil
}

func (p *Pipeline) SetWatcher(w Watcher) {
	if w != nil {
		p.watcher = w
	}
}

func (p *Pipeline) Index() *asset.Index {
	return p.index
}

func (p *Pipeline) Artifacts() vfs.FS {
	return p.artifacts
}

// ReadSnapshot prevents import commits while copying index/artifacts; its index is private and its VFS expires after the callback. The callback must not reenter the pipeline.
func (p *Pipeline) ReadSnapshot(read func(*asset.Index, vfs.FS)) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	// Keep stale IDs in the live index for metadata repair, but never export their cached artifacts.
	idx := p.index.Clone()
	for _, issue := range p.issues {
		if issue.Kind != MetaStale || p.byID[issue.ID] != nil || p.subs[issue.ID] != nil {
			continue
		}
		if e, ok := idx.Lookup(issue.ID); ok && e.Source == issue.Path {
			e.Missing = true
		}
	}
	read(idx, p.artifacts)
}

func (p *Pipeline) Revision() uint64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.rev
}

func (p *Pipeline) indexPath() string {
	return filepath.Join(p.cacheDir, "index.aetext")
}

func (p *Pipeline) saveIndex() error {
	if p.shared {
		return nil
	}
	// Do not truncate the last usable index if writing a newer generation fails. The asset index lock is still required; this replacement is not a CAS.
	if err := project.WriteAtomic(p.indexPath(), asset.WriteIndex(p.index)); err != nil {
		return errs.Wrap(err, errs.VFSIO, "cannot write the asset index")
	}
	return nil
}

func (p *Pipeline) Lookup(path string) (ids.AssetID, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.lookup(path)
}

// read gives an importer another source file: engine:// from the engine's embedded files, the rest from the project.
func (p *Pipeline) read(path string) ([]byte, error) {
	if rest, ok := strings.CutPrefix(path, "engine://"); ok {
		return fs.ReadFile(res.FS(), rest)
	}
	return os.ReadFile(p.Abs(path))
}

func (p *Pipeline) lookup(path string) (ids.AssetID, bool) {
	path = filepath.ToSlash(path)
	if sheet, name, ok := strings.Cut(path, SubSep); ok {
		if r, ok := p.byPath[sheet]; ok {
			for _, s := range r.subs {
				if s.name == name {
					return s.id, true
				}
			}
		}
		return ids.AssetID{}, false
	}
	r, ok := p.byPath[path]
	if !ok {
		return ids.AssetID{}, false
	}
	return r.id, true
}

func (p *Pipeline) PathOf(id ids.AssetID) (string, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.pathOf(id)
}

func (p *Pipeline) pathOf(id ids.AssetID) (string, bool) {
	r, ok := p.byID[id]
	if !ok {
		if r, ok := p.subs[id]; ok {
			for _, s := range r.subs {
				if s.id == id {
					return r.path + SubSep + s.name, true
				}
			}
		}
		return "", false
	}
	return r.path, true
}

// SubSep joins a sheet path and a cell name: "assets/hero.png#hero_000".
const SubSep = "#"

func (p *Pipeline) setSubRefs(r *record, subs []subRef) {
	for _, s := range r.subs {
		delete(p.subs, s.id)
	}
	r.subs = subs
	for _, s := range subs {
		p.subs[s.id] = r
	}
}

// putSubs writes the sub-assets of an import and buries those that are gone.
func (p *Pipeline) putSubs(r *record, subs []SubResult, batch *Batch) {
	keep := make([]subRef, 0, len(subs))
	for _, sr := range subs {
		deps := append([]ids.AssetID{r.id}, sr.Deps...)
		entry, err := p.writeEntry(sr.ID, sr.Kind, assetName(r.path)+"/"+sr.Name, r.path, deps, sr.Artifacts)
		if err != nil {
			batch.Failed[sr.ID] = err
			continue
		}
		p.putEntry(entry)
		batch.Imported = append(batch.Imported, entry)
		keep = append(keep, subRef{id: sr.ID, name: sr.Name})
	}
	for _, old := range r.subs {
		if !slices.ContainsFunc(keep, func(s subRef) bool { return s.id == old.id }) {
			p.bury(old.id, r.path+SubSep+old.name)
			p.deleteEntry(old.id)
			batch.Removed = append(batch.Removed, old.id)
			p.gravesDirty = true
		}
	}
	p.setSubRefs(r, keep)
}

func (p *Pipeline) Dependents(id ids.AssetID) []ids.AssetID {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.dependents(id)
}

func (p *Pipeline) dependents(id ids.AssetID) []ids.AssetID {
	var out []ids.AssetID
	for _, r := range p.byID {
		for _, d := range r.deps {
			if d == id {
				out = append(out, r.id)
				break
			}
		}
	}
	return out
}

func (p *Pipeline) Scan() (added, removed []ids.AssetID, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.scan()
}

func (p *Pipeline) scan() (added, removed []ids.AssetID, err error) {
	if err := project.CheckUpgrade(p.root); err != nil {
		return nil, nil, err
	}
	if err := p.requireNoPendingSourceRecovery(); err != nil {
		return nil, nil, err
	}
	w := newWalk()
	for _, root := range p.roots {
		if err := p.scanRoot(root, w, &added); err != nil {
			return nil, nil, err
		}
	}
	for path, r := range p.byPath {
		if w.seen[path] {
			continue
		}
		p.bury(r.id, path)
		for _, sr := range r.subs {
			p.bury(sr.id, path+SubSep+sr.name)
			if e, ok := p.index.Lookup(sr.id); ok {
				e.Missing = true
				p.dependencyChanged(sr.id)
			}
			removed = append(removed, sr.id)
		}
		p.setSubRefs(r, nil)
		delete(p.byPath, path)
		delete(p.byID, r.id)
		if r.group != "" {
			p.dropFromGroup(r.group, r.id)
		}
		removed = append(removed, r.id)
		if e, ok := p.index.Lookup(r.id); ok {
			e.Missing = true
			p.dependencyChanged(r.id)
		}
		p.log.Warn("asset source disappeared", log.F("path", path))
	}
	p.files, p.metas, p.invalidMeta = w.files, w.metas, w.invalid
	p.audit()
	if len(removed) > 0 {
		if err := p.saveGraves(); err != nil {
			p.log.Warn("cannot write the asset graveyard", log.F("err", err.Error()))
		}
	}
	if len(added) > 0 || len(removed) > 0 {
		p.rev++
	}
	return added, removed, nil
}

func (p *Pipeline) scanRoot(root string, w *walk, added *[]ids.AssetID) error {
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return nil
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (name == ".aego" || name[0] == '.') {
				return filepath.SkipDir
			}
			return nil
		}
		rel := p.rel(path)
		if strings.HasSuffix(path, MetaSuffix) {
			w.metas[rel] = true
			return nil
		}
		w.files[rel] = true
		imp, ok := p.imps.ForPath(path)
		if !ok {
			return nil
		}
		w.seen[rel] = true
		if existing, ok := p.byPath[rel]; ok {
			existing.importer = imp
			return nil
		}
		meta, sourceMeta, created, err := p.loadOrCreateMeta(path, imp)
		if err != nil {
			w.invalid = append(w.invalid, MetaIssue{Kind: MetaInvalid, Path: rel + MetaSuffix, Detail: err.Error()})
			p.log.Error("cannot read the meta file", log.F("path", rel), log.F("err", err.Error()))
			return nil
		}
		r := &record{path: rel, meta: meta, importer: imp}
		switch {
		case created && p.sourceTransactionMetas != nil:
			// Avoid creating sidecars outside the source transaction and its Undo history during the scan.
			return nil
		case created && p.mode == MetaReadOnly:
			r.derived = true
			meta.ID = derivedID(rel)
		case created:
			sourceMeta = WriteMeta(meta)
			if p.metadataCreateCheckpoint != nil {
				p.metadataCreateCheckpoint(rel + MetaSuffix)
			}
			if err := createNewMetadata(path+MetaSuffix, sourceMeta); err != nil {
				if os.IsExist(err) {
					// A different writer won the creation race. Never index bytes we did not read; a later scan can load that sidecar.
					p.log.Warn("metadata appeared during scan; retrying on the next scan", log.F("path", rel))
					return nil
				}
				p.log.Error("cannot write the meta file", log.F("path", rel), log.F("err", err.Error()))
				r.derived = true
				meta.ID = derivedID(rel)
				sourceMeta = nil
			} else {
				w.metas[rel+MetaSuffix] = true
			}
		default:
			if other, clash := p.byID[meta.ID]; clash {
				p.settle(r, other, added)
			}
		}
		r.captureMetadata(sourceMeta)
		r.id = meta.ID
		p.byPath[rel] = r
		p.byID[r.id] = r
		refs := make([]subRef, 0, len(meta.Subs))
		for _, sa := range meta.Subs {
			refs = append(refs, subRef{id: sa.ID, name: sa.Name})
		}
		p.setSubRefs(r, refs)
		*added = append(*added, r.id)
		return nil
	})
}

func createNewMetadata(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	return errors.Join(writeErr, f.Close())
}

func (p *Pipeline) rel(path string) string {
	r, err := filepath.Rel(p.root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(r)
}

func (p *Pipeline) abs(rel string) string {
	return filepath.Join(p.root, filepath.FromSlash(rel))
}

func (p *Pipeline) loadOrCreateMeta(path string, imp Importer) (*Meta, []byte, bool, error) {
	metaPath := path + MetaSuffix
	data, err := os.ReadFile(metaPath)
	if err == nil {
		m, err := ParseMeta(data, p.rel(metaPath))
		if err != nil {
			return nil, nil, false, err
		}
		if m.Importer == "" {
			m.Importer = imp.ID()
		}
		for key, def := range imp.Defaults() {
			if _, ok := m.Settings[key]; !ok {
				m.Settings[key] = def
			}
		}
		return m, data, false, nil
	}
	if !os.IsNotExist(err) {
		return nil, nil, false, err
	}
	return NewMeta(imp.ID(), imp.Version(), imp.Defaults()), nil, true, nil
}

func (p *Pipeline) ImportAll() (*Batch, error) {
	return p.ImportAllContext(context.Background())
}

// ImportAllContext stops between files and finishes the index and atlas groups already touched.
func (p *Pipeline) ImportAllContext(ctx context.Context) (*Batch, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	all := make([]ids.AssetID, 0, len(p.byID))
	for id := range p.byID {
		all = append(all, id)
	}
	sort.Slice(all, func(i, j int) bool {
		return p.byID[all[i]].path < p.byID[all[j]].path
	})
	return p.importContext(ctx, all...)
}

func (p *Pipeline) Import(list ...ids.AssetID) (*Batch, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.importIDs(list...)
}

func (p *Pipeline) importIDs(list ...ids.AssetID) (*Batch, error) {
	return p.importContext(context.Background(), list...)
}

func (p *Pipeline) importContext(ctx context.Context, list ...ids.AssetID) (*Batch, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := project.CheckUpgrade(p.root); err != nil {
		return nil, err
	}
	if err := p.requireNoPendingSourceRecovery(); err != nil {
		return nil, err
	}
	batch := &Batch{Failed: map[ids.AssetID]error{}}
	clearedError := false
	groupsTouched := map[string]bool{}
	for g := range p.stale {
		groupsTouched[g] = true
	}
	clear(p.stale)

	for _, id := range list {
		if ctx.Err() != nil {
			break
		}
		r, ok := p.byID[id]
		if !ok {
			continue
		}
		var start time.Time
		if p.diagnostics != nil {
			start = time.Now()
		}
		res, key, err := p.importOne(r)
		if p.diagnostics != nil {
			switch {
			case errs.Has(err, errs.AssetSourceUnstable):
				p.diagnostics.Count(stats.ImportRetry)
			case err != nil:
				p.diagnostics.Count(stats.ImportFailed)
			case res == nil:
				p.diagnostics.Count(stats.CacheHit)
			default:
				p.diagnostics.Duration(stats.Import, time.Since(start))
			}
		}
		if err != nil {
			if errs.Has(err, errs.AssetSourceUnstable) {
				batch.Retry = append(batch.Retry, id)
				continue
			}
			batch.Failed[id] = err
			r.err = err.Error()
			p.log.Error("import failed", log.F("path", r.path), log.F("err", err.Error()))
			continue
		}
		// Restoring previously compiled bytes can clear an error without writing an artifact.
		clearedError = clearedError || r.err != ""
		r.err = ""
		if res == nil {
			continue
		}
		if r.group != "" && r.group != res.Group {
			oldGroup := r.group
			p.dropFromGroup(oldGroup, id)
			groupsTouched[oldGroup] = true
		}
		r.key = key
		r.group = res.Group
		r.deps = res.Deps
		if res.Group != "" {
			p.addToGroup(res.Group, id, res)
			groupsTouched[res.Group] = true
			continue
		}
		entry, err := p.writeArtifacts(r, res)
		if err != nil {
			batch.Failed[id] = err
			r.err = err.Error()
			continue
		}
		p.putEntry(entry)
		batch.Imported = append(batch.Imported, entry)
		if len(res.Subs) > 0 || len(r.subs) > 0 {
			p.putSubs(r, res.Subs, batch)
		}
	}
	if p.gravesDirty {
		if err := p.saveGraves(); err != nil {
			p.log.Warn("cannot write the asset graveyard", log.F("err", err.Error()))
		}
	}

	for group := range groupsTouched {
		oldPage, hadPage := p.pages[group]
		entries, failed, err := p.finalizeGroup(group)
		if err != nil {
			p.log.Error("import group failed", log.F("group", group), log.F("err", err.Error()))
			for _, id := range p.groups[group] {
				batch.Failed[id] = err
				if r := p.byID[id]; r != nil {
					r.err = err.Error()
				}
			}
			continue
		}
		if hadPage && len(p.groups[group]) == 0 {
			batch.Removed = append(batch.Removed, oldPage)
		}
		for id, ferr := range failed {
			batch.Failed[id] = ferr
			if r := p.byID[id]; r != nil {
				r.err = ferr.Error()
				p.log.Error("import failed", log.F("path", r.path), log.F("err", ferr.Error()))
			}
		}
		batch.Imported = append(batch.Imported, entries...)
	}

	if clearedError || len(batch.Imported) > 0 || len(batch.Failed) > 0 || len(batch.Removed) > 0 {
		p.rev++
	}
	p.index.Sort()
	if err := p.saveIndex(); err != nil {
		return batch, err
	}
	return batch, ctx.Err()
}

func (p *Pipeline) importOne(r *record) (*Result, string, error) {
	if err := p.checkMetadataSnapshot(r); err != nil {
		return nil, "", err
	}
	full := p.abs(r.path)
	before, err := os.Stat(full)
	if err != nil {
		return nil, "", errs.Wrap(err, errs.VFSIO, "cannot stat the asset source")
	}
	source, err := os.ReadFile(full)
	if err != nil {
		return nil, "", errs.Wrap(err, errs.VFSIO, "cannot read the asset source")
	}
	after, err := os.Stat(full)
	if err != nil {
		return nil, "", errs.Wrap(err, errs.VFSIO, "cannot stat the asset source")
	}
	if len(source) == 0 ||
		int64(len(source)) != after.Size() ||
		before.Size() != after.Size() ||
		!before.ModTime().Equal(after.ModTime()) {
		return nil, "", errs.New(errs.AssetSourceUnstable, "asset source is still being written",
			log.F("path", r.path))
	}
	ctx := &ImportContext{
		ID:         r.id,
		Path:       r.path,
		Source:     source,
		Meta:       r.meta,
		Log:        p.log,
		Lookup:     p.lookup,
		Read:       p.read,
		SourcePath: p.pathOf,
	}
	if err := p.resolveMetadata(r, ctx); err != nil {
		return nil, "", err
	}
	var salt []byte
	if imp, ok := r.importer.(CacheSalter); ok {
		salt, err = imp.CacheSalt(ctx)
		if err != nil {
			return nil, "", err
		}
	}
	r.sourceSize = int64(len(source))
	key := p.cacheKey(r, source, r.deps, salt)
	if key == r.key && r.group == "" {
		if e, ok := p.index.Lookup(r.id); ok && !e.Missing {
			if err := p.checkMetadataSnapshot(r); err != nil {
				return nil, "", err
			}
			return nil, key, nil
		}
	}
	res, err := r.importer.Import(ctx)
	if err != nil {
		return nil, "", err
	}
	if res == nil {
		return nil, "", errs.New(errs.AssetImportFailed, "importer returned no result", log.F("path", r.path))
	}
	if err := p.checkMetadataSnapshot(r); err != nil {
		return nil, "", err
	}
	return res, p.cacheKey(r, source, res.Deps, salt), nil
}

func (p *Pipeline) cacheKey(r *record, source []byte, deps []ids.AssetID, salts ...[]byte) string {
	h := sha256.New()
	h.Write(source)
	h.Write(canonicalSettings(r.meta.Settings))
	if len(r.meta.Subs) > 0 {
		h.Write(canonicalSubs(r.meta.Subs))
	}
	writeUint(h, uint64(r.importer.Version()))
	writeUint(h, PipelineVersion)
	h.Write([]byte(r.importer.ID()))
	for _, salt := range salts {
		writeUint(h, uint64(len(salt)))
		h.Write(salt)
	}
	sourceDeps := false
	if salter, ok := r.importer.(SourceDependencies); ok {
		sourceDeps = salter.SourceDependencies()
	}
	for _, dep := range deps {
		if sourceDeps {
			h.Write([]byte(dep.String()))
			continue
		}
		if e, ok := p.index.Lookup(dep); ok {
			for _, a := range e.Artifacts {
				h.Write([]byte(a.Hash))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func writeUint(h interface{ Write([]byte) (int, error) }, v uint64) {
	var b [8]byte
	for i := 0; i < 8; i++ {
		b[i] = byte(v >> (i * 8))
	}
	h.Write(b[:])
}

func (p *Pipeline) addToGroup(group string, id ids.AssetID, res *Result) {
	members := p.groups[group]
	for _, existing := range members {
		if existing == id {
			p.groupResults[group][id] = res
			return
		}
	}
	p.groups[group] = append(members, id)
	if p.groupResults == nil {
		p.groupResults = map[string]map[ids.AssetID]*Result{}
	}
	if p.groupResults[group] == nil {
		p.groupResults[group] = map[ids.AssetID]*Result{}
	}
	p.groupResults[group][id] = res
}

func (p *Pipeline) writeArtifacts(r *record, res *Result) (asset.Entry, error) {
	return p.writeEntry(r.id, res.Kind, assetName(r.path), r.path, res.Deps, res.Artifacts)
}

func (p *Pipeline) writeEntry(id ids.AssetID, kind asset.ArtifactKind, aname, source string, deps []ids.AssetID, arts []Produced) (asset.Entry, error) {
	entry := asset.Entry{
		ID:     id,
		Kind:   kind,
		Name:   aname,
		Source: source,
		Deps:   deps,
	}
	for _, a := range arts {
		name := a.Name
		if name == "" {
			name = id.String() + artifactExt(a.Kind)
		}
		path := "cache://artifacts/" + name
		if err := p.artifacts.WriteFile(path, a.Data); err != nil {
			return asset.Entry{}, err
		}
		sum := sha256.Sum256(a.Data)
		entry.Artifacts = append(entry.Artifacts, asset.Artifact{
			Kind: a.Kind,
			Path: path,
			Hash: hex.EncodeToString(sum[:8]),
			Size: int64(len(a.Data)),
		})
	}
	return entry, nil
}

func artifactExt(kind asset.ArtifactKind) string {
	switch kind {
	case asset.ArtTexture, asset.ArtAtlasPage:
		return ".aetex"
	case asset.ArtSpriteRegion:
		return ".aereg"
	case asset.ArtScene:
		return ".aescene"
	case asset.ArtPrefab:
		return ".aeprefab"
	case asset.ArtMesh:
		return ".aems"
	case asset.ArtScript:
		return ".aesb"
	case asset.ArtData:
		return ".aedata"
	case asset.ArtTable:
		return ".aetable"
	case asset.ArtAudio:
		return ".aeau"
	case asset.ArtAnim:
		return ".aean"
	case asset.ArtCtrl:
		return ".aect"
	case asset.ArtFont:
		return ".aefn"
	case asset.ArtLocales:
		return ".aelob"
	case asset.ArtVideo:
		return ".aevi"
	case asset.ArtVideoPoster:
		return ".aevposter"
	case asset.ArtSequence:
		return ".aesequenceb"
	case asset.ArtDialogue:
		return ".aedialogueb"
	case asset.ArtUIDocument:
		return ".aeuib"
	case asset.ArtTileSet:
		return ".aets"
	}
	return ".bin"
}

func assetName(path string) string {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	dir := filepath.ToSlash(filepath.Dir(path))
	if dir == "." {
		return name
	}
	return dir + "/" + name
}

const maxRetries = 5

func (p *Pipeline) Watch(quiet time.Duration, fn func(*Batch)) (func(), error) {
	if quiet <= 0 {
		quiet = 150 * time.Millisecond
	}
	interval := quiet / 2
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	pending := map[string]ChangeKind{}
	attempts := map[string]int{}
	var timer *time.Timer
	var stopped bool

	var schedule func()
	fire := func() {
		p.pmu.Lock()
		if stopped || len(pending) == 0 {
			p.pmu.Unlock()
			return
		}
		paths := make(map[string]ChangeKind, len(pending))
		for k, v := range pending {
			paths[k] = v
		}
		pending = map[string]ChangeKind{}
		p.pmu.Unlock()

		batch, err := p.applyChanges(paths)
		if err != nil {
			p.log.Error("import batch failed", log.F("err", err.Error()))
		}
		if batch == nil {
			return
		}
		if len(batch.Retry) > 0 {
			p.pmu.Lock()
			for _, id := range batch.Retry {
				path, ok := p.PathOf(id)
				if !ok || attempts[path] >= maxRetries {
					continue
				}
				attempts[path]++
				pending[path] = ChangeWrite
			}
			p.pmu.Unlock()
			schedule()
		}
		p.pmu.Lock()
		for _, e := range batch.Imported {
			delete(attempts, e.Source)
		}
		p.pmu.Unlock()
		if !batch.Empty() {
			fn(batch)
		}
	}
	schedule = func() {
		p.pmu.Lock()
		defer p.pmu.Unlock()
		if stopped || len(pending) == 0 {
			return
		}
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(quiet, fire)
	}

	stop, err := p.watcher.Start(p.root, []string{".aego", ".git", "exports", "native"}, interval, func(changes []Change) {
		p.pmu.Lock()
		for _, c := range changes {
			pending[strings.TrimSuffix(c.Path, MetaSuffix)] = c.Kind
		}
		p.pmu.Unlock()
		schedule()
	})
	if err != nil {
		return nil, err
	}
	return func() {
		p.pmu.Lock()
		stopped = true
		if timer != nil {
			timer.Stop()
		}
		p.pmu.Unlock()
		stop()
	}, nil
}

func (p *Pipeline) applyChanges(paths map[string]ChangeKind) (*Batch, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch, err := p.applyChangesLocked(paths)
	if batch != nil {
		batch.published = make(map[ids.AssetID]*asset.Entry, len(batch.Imported))
		for _, entry := range batch.Imported {
			batch.published[entry.ID], _ = p.index.Lookup(entry.ID)
		}
		for id := range batch.Failed {
			batch.published[id], _ = p.index.Lookup(id)
		}
	}
	return batch, err
}

func (p *Pipeline) applyChangesLocked(paths map[string]ChangeKind) (*Batch, error) {
	// Remember dependencies before scan removes a source from byPath. Removing an include must invalidate consumers just as writing an include does.
	dirty := map[ids.AssetID]bool{}
	for path := range paths {
		if r, ok := p.byPath[path]; ok {
			for _, dep := range p.dependents(r.id) {
				dirty[dep] = true
			}
		}
	}
	_, removed, err := p.scan()
	if err != nil {
		return nil, err
	}
	// Missing supplemental inputs have no prior AssetID dependency, so recheck keys on file events to repair failures. Unchanged keys still avoid compilation and artifact writes.
	for id, r := range p.byID {
		if _, ok := r.importer.(CacheSalter); ok && len(paths) > 0 {
			dirty[id] = true
		}
	}
	for path, kind := range paths {
		r, ok := p.byPath[path]
		if !ok {
			continue
		}
		if kind == ChangeRemove {
			removed = append(removed, r.id)
			continue
		}
		dirty[r.id] = true
		for _, dep := range p.dependents(r.id) {
			dirty[dep] = true
		}
		if r.group != "" {
			for _, member := range p.groups[r.group] {
				dirty[member] = true
			}
		}
	}
	if len(dirty) == 0 && len(removed) == 0 && len(p.stale) == 0 {
		return nil, nil
	}
	metadataFailed := map[ids.AssetID]error{}
	for name := range paths {
		if r := p.byPath[name]; r != nil {
			if err := p.reloadMetadata(r); err != nil {
				metadataFailed[r.id] = err
				r.err = err.Error()
			}
		}
	}
	list := make([]ids.AssetID, 0, len(dirty))
	for id := range dirty {
		if metadataFailed[id] != nil {
			continue
		}

		if _, exists := p.byID[id]; exists {
			list = append(list, id)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return p.byID[list[i]].path < p.byID[list[j]].path
	})
	batch, err := p.importIDs(list...)
	if batch != nil {
		for id, err := range metadataFailed {
			batch.Failed[id] = err
		}
		batch.Removed = append(batch.Removed, removed...)
	}
	return batch, err
}

func (p *Pipeline) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.saveIndex()
	if p.unlock != nil {
		p.unlock()
		p.unlock = nil
	}
}

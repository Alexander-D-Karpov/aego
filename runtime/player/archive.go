package player

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/osfs"
	"go.akarpov.ru/aego/vfs/pakfs"
)

type archiveOpener func(name string) (io.ReaderAt, int64, io.Closer, error)

type archiveSource struct {
	lease  io.Closer
	byPath map[string]*packageReader
	packs  []*packageReader
}

type packageReader struct {
	metrics   *stats.Diagnostics
	spec      bundle.Package
	open      archiveOpener
	lock      chan struct{}
	artifacts map[string]asset.Artifact
	owners    map[ids.AssetID]string
	pak       *pakfs.Archive
	file      io.Closer
}

func (s *archiveSource) Close() error {
	var err error
	for _, p := range s.packs {
		if p.file != nil {
			err = errors.Join(err, p.file.Close())
			p.file = nil
		}
	}
	if s.lease != nil {
		err = errors.Join(err, s.lease.Close())
		s.lease = nil
	}
	return err
}

func (s *archiveSource) Exists(name string) bool      { return s.byPath[name] != nil }
func (*archiveSource) WriteFile(string, []byte) error { return errors.New("game archive is read-only") }
func (s *archiveSource) Open(name string) (vfs.File, error) {
	return s.OpenContext(context.Background(), name)
}

func (s *archiveSource) OpenContext(ctx context.Context, name string) (vfs.File, error) {
	p := s.byPath[name]
	if p == nil {
		return nil, errs.New(errs.VFSNotFound, "game file absent from package catalog")
	}
	a, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	return a.OpenContext(ctx, name)
}

// The mount owns the descriptor. A cancelled first open leaves the package available for retry.
func (p *packageReader) load(ctx context.Context) (*pakfs.Archive, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case p.lock <- struct{}{}:
	}
	defer func() { <-p.lock }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.pak != nil {
		p.metrics.Count(stats.CacheHit)
		return p.pak, nil
	}
	if p.metrics != nil {
		start := time.Now()
		defer func() {
			if p.pak == nil {
				p.metrics.Count(stats.PackageFailed)
			} else {
				p.metrics.Duration(stats.PackageLoad, time.Since(start))
			}
		}()
	}
	r, size, f, err := p.open(p.spec.Archive)
	defer func() {
		if f != nil && p.pak == nil {
			f.Close()
		}
	}()
	if err != nil {
		return nil, err
	}
	if p.spec.Size != 0 && p.spec.Size != size {
		return nil, errs.New(errs.AssetBadArtifact, "package size differs from manifest")
	}
	a, err := pakfs.OpenCatalog(ctx, r, size, p.spec.Table, len(p.artifacts))
	if err != nil {
		return nil, err
	}
	if hex.EncodeToString(a.TableHash[:])+".aepak" != p.spec.Archive || len(a.Entries) != len(p.artifacts) {
		return nil, errs.New(errs.AssetBadArtifact, "game archive differs from manifest")
	}

	for _, e := range a.Entries {
		item, ok := p.artifacts[e.Path]
		if !ok || item.Kind != e.Kind || item.Size != int64(e.UncompressedSize) || item.Hash != hex.EncodeToString(e.SHA256[:8]) {
			return nil, errs.New(errs.AssetBadArtifact, "game archive entry differs from manifest")
		}
		if p.spec.Table != 0 && !e.AssetID.IsZero() {
			if p.owners[e.AssetID] != e.Path {
				return nil, errs.New(errs.AssetBadArtifact, "package asset identity differs from manifest")
			}

		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.pak, p.file = a, f
	return a, nil
}

func mountPackages(d *bundle.Data, metrics *stats.Diagnostics, lease io.Closer, open archiveOpener) (*bundle.Data, *vfs.VFS, error) {
	list := d.Packages
	legacy := d.Archive != ""
	if legacy {
		list = []bundle.Package{{ID: "core", Archive: d.Archive}}
	}
	if len(list) == 0 {
		return nil, nil, errs.New(errs.AssetBadIndex, "no game archives")
	}
	src := &archiveSource{lease: lease, byPath: map[string]*packageReader{}}
	owners := map[ids.AssetID]string{}
	for _, spec := range list {
		p := &packageReader{metrics: metrics, spec: spec, open: open, lock: make(chan struct{}, 1), artifacts: map[string]asset.Artifact{}, owners: owners}
		src.packs = append(src.packs, p)
		for _, path := range spec.Paths {
			src.byPath[path] = p
		}
	}
	var total int64
	var invalid error
	d.Index.Each(func(e *asset.Entry) {
		if invalid != nil {
			return
		}
		for _, a := range e.Artifacts {
			path, ok := strings.CutPrefix(a.Path, bundle.Scheme+"://")
			if legacy {
				src.byPath[path] = src.packs[0]
			}
			p := src.byPath[path]
			if !ok || p == nil || a.Size < 0 || a.Size > pakfs.MaxEntryBytes || len(src.byPath) > pakfs.MaxEntries {
				invalid = errs.New(errs.AssetBadArtifact, "invalid game artifact in package catalog")
				return
			}
			if p.spec.ID != "core" && (a.Kind == asset.ArtScript || a.Kind == asset.ArtShader || e.ID == d.Game.MainScene) {
				invalid = errs.New(errs.AssetBadArtifact, "startup scene and executable content must be in core")
				return
			}
			if prev, found := p.artifacts[path]; found {
				if prev.Kind != a.Kind || prev.Size != a.Size || prev.Hash != a.Hash {
					invalid = errs.New(errs.AssetBadArtifact, "inconsistent package aliases")
					return
				}
			} else {
				total += a.Size
				p.artifacts[path] = a
			}
			if !legacy && a.Kind == e.Kind && owners[e.ID] == "" {
				owners[e.ID] = path
			}
		}
	})
	if invalid != nil {
		return nil, nil, invalid
	}
	if total > pakfs.MaxTotalUncompressed {
		return nil, nil, errs.New(errs.AssetBadArtifact, "combined package contents exceed limit")
	}
	for _, p := range src.packs {
		if !legacy && len(p.artifacts) != len(p.spec.Paths) {
			return nil, nil, errs.New(errs.AssetBadArtifact, "package path not in game index")
		}
	}
	if _, err := src.packs[0].load(context.Background()); err != nil {
		return nil, nil, err
	}
	files, err := vfs.New(vfs.Mount{Scheme: bundle.Scheme, Source: src, ReadOnly: true})
	if err != nil {
		src.Close()
		return nil, nil, err
	}
	return d, files, nil
}

func mountArchiveFile(d *bundle.Data, dir string, metrics *stats.Diagnostics, lease io.Closer) (*bundle.Data, *vfs.VFS, error) {
	return mountPackages(d, metrics, lease, func(name string) (io.ReaderAt, int64, io.Closer, error) {
		f, err := (osfs.Dir{Root: dir}).Open(name)
		if err != nil {
			return nil, 0, nil, errs.Wrap(err, errs.AssetNotMounted, "cannot open game archive")
		}
		return f, f.Size(), f, nil
	})
}

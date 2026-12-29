package player

import (
	"bytes"
	"io"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/memfs"
)

type remoteArchive struct {
	name   string
	size   int64
	reader io.ReaderAt
}

type Bundle struct {
	Manifest   []byte
	Files      map[string][]byte
	remote     map[string]remoteArchive
	generation string
}

func MountBytes(b *Bundle) (*bundle.Data, *vfs.VFS, error) { return mountBytes(b, nil) }
func mountBytes(b *Bundle, m *stats.Diagnostics) (*bundle.Data, *vfs.VFS, error) {
	d, err := bundle.DecodeData(b.Manifest, bundle.ManifestFile)
	if err != nil {
		return nil, nil, err
	}

	if len(b.remote) > 0 {
		if d.Generation != b.generation || len(b.remote) != max(1, len(d.Packages)) || d.Archive == "" && len(d.Packages) == 0 {
			return nil, nil, errs.New(errs.AssetBadArtifact, "remote package generation differs from manifest")
		}
		for _, pkg := range d.Packages {
			r, ok := b.remote[pkg.Archive]
			if !ok || r.reader == nil || r.size != pkg.Size || r.name != pkg.Archive {
				return nil, nil, errs.New(errs.AssetBadArtifact, "remote package differs from catalog")
			}
		}
	}
	if d.Archive != "" || len(d.Packages) > 0 {
		return mountPackages(d, m, nil, func(name string) (io.ReaderAt, int64, io.Closer, error) {
			if len(b.remote) > 0 {
				r, ok := b.remote[name]
				if !ok || r.reader == nil || r.name != name {
					return nil, 0, nil, errs.New(errs.AssetBadArtifact, "remote archive differs from manifest")
				}
				return r.reader, r.size, nil, nil
			}
			raw, ok := b.Files[name]
			if !ok {
				return nil, 0, nil, errs.New(errs.AssetNotMounted, "download is missing the game archive")
			}
			return bytes.NewReader(raw), int64(len(raw)), nil, nil
		})
	}
	prefix := bundle.Scheme + "://"
	var bad error
	d.Index.Each(func(e *asset.Entry) {
		for _, a := range e.Artifacts {
			rel, ok := strings.CutPrefix(a.Path, prefix)
			if !ok || bad != nil {
				continue
			}
			data, ok := b.Files[rel]
			switch {
			case !ok:
				bad = errs.New(errs.AssetNotMounted, "the game data is missing a file", log.F("path", rel))
			case int64(len(data)) != a.Size:
				bad = errs.New(errs.VFSIO, "a game data file differs from the manifest", log.F("path", rel), log.F("size", len(data)), log.F("want", a.Size))
			}
		}
	})
	if bad != nil {
		return nil, nil, bad
	}
	v, err := vfs.New(vfs.Mount{Scheme: bundle.Scheme, Source: memfs.New(b.Files), ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	return d, v, nil
}

func (p *Player) mount() (*bundle.Data, *vfs.VFS, error) {
	if p.cfg.Bundle != nil {
		return mountBytes(p.cfg.Bundle, p.cfg.Diagnostics)
	}
	return mount(p.cfg.Data, p.cfg.Diagnostics)
}

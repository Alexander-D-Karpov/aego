package player

import (
	"encoding/hex"
	"io"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs"
	"go.akarpov.ru/aego/vfs/osfs"
	"go.akarpov.ru/aego/vfs/pakfs"
)

// Native readers retain one descriptor through the VFS mount lease.
type archiveSource struct {
	*pakfs.Archive
	backing io.Closer
}

func (s *archiveSource) Close() error {
	if s.backing != nil {
		return s.backing.Close()
	}
	return nil
}

func mountArchive(d *bundle.Data, pak *pakfs.Archive, backing io.Closer) (*bundle.Data, *vfs.VFS, error) {
	if hex.EncodeToString(pak.TableHash[:])+".aepak" != d.Archive {
		return nil, nil, errs.New(errs.AssetBadArtifact, "game archive differs from manifest")
	}
	entries := make(map[string]*pakfs.Entry, len(pak.Entries))
	for i := range pak.Entries {
		e := &pak.Entries[i]
		entries[e.Path] = e
	}
	referenced := make(map[string]bool, len(entries))
	var mismatch error
	d.Index.Each(func(e *asset.Entry) {
		for _, a := range e.Artifacts {
			path, ok := strings.CutPrefix(a.Path, bundle.Scheme+"://")
			entry := entries[path]
			referenced[path] = true
			if !ok || entry == nil || entry.Kind != a.Kind || int64(entry.UncompressedSize) != a.Size || hex.EncodeToString(entry.SHA256[:8]) != a.Hash {
				mismatch = errs.New(errs.AssetBadArtifact, "game archive entry differs from manifest", log.F("path", a.Path))
				return
			}
		}
	})
	if mismatch != nil {
		return nil, nil, mismatch
	}
	if len(referenced) != len(entries) {
		return nil, nil, errs.New(errs.AssetBadArtifact, "game archive contains entries outside the manifest")
	}
	files, err := vfs.New(vfs.Mount{Scheme: bundle.Scheme, Source: &archiveSource{pak, backing}, ReadOnly: true})
	return d, files, err
}

func mountArchiveFile(d *bundle.Data, dir string) (*bundle.Data, *vfs.VFS, error) {
	f, err := (osfs.Dir{Root: dir}).Open(d.Archive)
	if err != nil {
		return nil, nil, errs.Wrap(err, errs.AssetNotMounted, "cannot open game archive")
	}
	pak, err := pakfs.Open(f, f.Size())
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	d, v, err := mountArchive(d, pak, f)
	if err != nil {
		f.Close()
	}
	return d, v, err
}

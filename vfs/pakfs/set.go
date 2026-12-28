package pakfs

import (
	"context"
	"errors"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/vfs"
)

// Set indexes a single generation of validated archives without overlay precedence.
type Set struct {
	paths  map[string]*Archive
	assets map[ids.AssetID]string
}

func NewSet(archives ...*Archive) (*Set, error) {
	s := &Set{paths: make(map[string]*Archive), assets: make(map[ids.AssetID]string)}
	var size uint64
	for _, a := range archives {
		if a == nil || a.reader == nil || len(a.byPath) != len(a.Entries) {
			return nil, badPak("invalid archive in set")
		}
		if len(a.Entries) > MaxEntries-len(s.paths) {
			return nil, badPak("combined entry count exceeds limit")
		}
		for i, e := range a.Entries {
			if s.paths[e.Path] != nil {
				return nil, badPak("conflicting path " + e.Path)
			}
			if idx, ok := a.byPath[e.Path]; !ok || idx != i {
				return nil, badPak("archive index changed")
			}
			if e.UncompressedSize > MaxTotalUncompressed-size {
				return nil, badPak("combined decoded size exceeds limit")
			}
			size += e.UncompressedSize
			s.paths[e.Path] = a
			if e.AssetID != (ids.AssetID{}) {
				if name, ok := s.assets[e.AssetID]; ok {
					return nil, badPak("conflicting asset in " + name + " and " + e.Path)
				}
				s.assets[e.AssetID] = e.Path
			}
		}
	}
	return s, nil
}

func (s *Set) Path(id ids.AssetID) (string, bool) {
	name, ok := s.assets[id]
	return name, ok
}

func (s *Set) Exists(name string) bool { return s.paths[name] != nil }

func (s *Set) Open(name string) (vfs.File, error) {
	return s.OpenContext(context.Background(), name)
}

func (s *Set) OpenContext(ctx context.Context, name string) (vfs.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a := s.paths[name]
	if a == nil {
		return nil, errs.New(errs.VFSNotFound, "file not found in package set")
	}
	return a.OpenContext(ctx, name)
}

func (*Set) WriteFile(string, []byte) error { return errors.New("package set is read-only") }

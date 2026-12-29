package export

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"

	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/vfs"
)

type Snapshot struct {
	content    map[string][sha256.Size]byte
	captured   *project.Project
	generation uint64
	idx        *asset.Index
	files      vfs.FS
	assets     []pipeline.AssetInfo
	issues     []pipeline.MetaIssue
	current    *pipeline.Pipeline
	capture    []problems.Diagnostic
	// DirtySources are authoring source/metadata buffers not represented by this imported snapshot.
	DirtySources []string
}

func Take(pl *pipeline.Pipeline) *Snapshot {
	gen := pl.Revision()
	issues, _ := pl.MetaIssues()
	s := &Snapshot{generation: gen, assets: pl.Assets(), issues: slices.Clone(issues), current: pl}
	pl.ReadSnapshot(func(idx *asset.Index, files vfs.FS) {
		s.idx = idx
		s.content = make(map[string][sha256.Size]byte)
		s.files, s.capture = freezeArtifacts(idx, files, s.content)
	})
	return s
}

func Fresh(p *project.Project) (*Snapshot, func(), error) {
	return fresh(context.Background(), p, nil)
}

func fresh(ctx context.Context, p *project.Project, onImport func()) (*Snapshot, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	ws, err := projects.OpenWorkspace(p, "", false)
	if err != nil {
		return nil, nil, err
	}
	imps, err := run.Importers(ws)
	if err != nil {
		return nil, nil, err
	}
	pl, err := pipeline.Open(p, imps, log.Nop())
	if err != nil {
		return nil, nil, err
	}
	if _, _, err := pl.Scan(); err != nil {
		pl.Close()
		return nil, nil, err
	}
	if onImport != nil {
		onImport()
	}
	if b, err := pl.ImportAllContext(ctx); err != nil || len(b.Retry) != 0 {
		if err == nil {
			err = errors.New("assets changed during import. Refresh before exporting")
		}
		pl.Close()
		return nil, nil, err
	}
	snap := Take(pl)
	if err := ctx.Err(); err != nil {
		pl.Close()
		return nil, nil, err
	}
	return snap, pl.Close, nil
}

func (s *Snapshot) Revision() uint64 {
	return max(1, s.generation)
}

func (s *Snapshot) Index() *asset.Index {
	return s.idx
}

func (s *Snapshot) Artifacts() vfs.FS {
	return s.files
}

// BindProject detaches mutable settings and sections on the document owner thread before the worker starts.
func (s *Snapshot) BindProject(p *project.Project) {
	s.captured = p.Clone()
}

func (s *Snapshot) ProjectOr(p *project.Project) *project.Project {
	if s != nil && s.captured != nil {
		return s.captured
	}
	return p
}

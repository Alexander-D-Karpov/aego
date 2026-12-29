package export

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/app/export/icon"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/project"
)

func buildIdentity(projectInputs, runtimeInputs string) string {
	sum := sha256.Sum256([]byte("aego-build-v1/" + projectInputs + "/" + runtimeInputs))
	return hex.EncodeToString(sum[:])
}

func (s *Snapshot) identity(p *project.Project, target, profile string, opt Options) string {
	var digest [sha256.Size]byte
	if p.Icon != "" {
		if b, err := icon.ReadProjectPNG(p.Root, p.Icon); err == nil {
			digest = sha256.Sum256(b)
		}
	}
	return s.inputDigest(p, target, profile, opt, digest)
}

func (s *Snapshot) inputDigest(p *project.Project, target, profile string, opt Options, iconHash [sha256.Size]byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "aego-input-v2/%q/%q/%q/%s", engine.Version, target, profile, p.BuildRevision())
	if p.Icon != "" {
		fmt.Fprintf(h, "/icon/%x", iconHash)
	}
	if opt.Application.AppID != "" {
		fmt.Fprintf(h, "/app/%q", opt.Application.AppID)
	}
	if opt.PresetID != "" {
		fmt.Fprintf(h, "/preset/%q", opt.PresetID)
	}
	if opt.SinglePackage {
		h.Write([]byte("/single-package"))
	}
	if opt.Split {
		h.Write([]byte("/split"))
	}
	if opt.Stored {
		h.Write([]byte("/stored"))
	}
	if opt.MaxBytes > 0 {
		fmt.Fprintf(h, "/limit=%d", opt.MaxBytes)
	}
	if opt.StartMuted {
		h.Write([]byte("/start-muted"))
	}
	fmt.Fprintf(h, "/prefabs/%t/%q", opt.TrimPrefabs, opt.PrefabFolders)
	assets := slices.Clone(s.assets)
	slices.SortFunc(assets, func(a, b pipeline.AssetInfo) int { return asset.CompareID(a.ID, b.ID) })
	for _, a := range assets {
		if e, ok := s.idx.Lookup(a.ID); ok && !e.Missing && !s.exportSkip(e) {
			fmt.Fprintf(h, "/%s/%q/%d/%q", a.ID, a.Importer, a.ImporterVersion, a.InputHash)
		}
	}
	files := s.idx.Entries()
	slices.SortFunc(files, func(a, b *asset.Entry) int { return asset.CompareID(a.ID, b.ID) })
	for _, e := range files {
		if e.Missing || s.exportSkip(e) {
			continue
		}
		fmt.Fprintf(h, "/%s/%q/%q/%q", e.ID, e.Source, e.Kind, e.Name)
		for _, d := range e.Deps {
			fmt.Fprintf(h, "/%s", d)
		}
		for _, a := range e.Artifacts {
			fmt.Fprintf(h, "/%q/%q/%d/%s", a.Name, a.Kind, a.Size, a.Hash)
			if sum, ok := s.content[a.Path]; ok {
				h.Write(sum[:])
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Snapshot) verifyInputs() []problems.Diagnostic {
	if s.current == nil {
		return nil
	}
	var out []problems.Diagnostic
	for _, a := range s.assets {
		if a.Error != "" || a.Importer == "" {
			continue
		}
		e, ok := s.idx.Lookup(a.ID)
		if !ok || e.Missing || s.exportSkip(e) {
			continue
		}
		if err := s.current.VerifyCurrent(a.ID); err != nil {
			out = append(out, diag(CodeImport, problems.Error, err.Error(), a.Path))
		}
	}
	if s.generation != s.current.Revision() {
		out = append(out, diag(CodeImport, problems.Error, "the import index changed after capture. Check the project again", project.FileName))
	}
	return out
}

func (s *Snapshot) verifyProject(p *project.Project) []problems.Diagnostic {
	ds := s.verifyInputs()
	if s.current != nil {
		if err := p.CheckCurrent(); err != nil {
			ds = append(ds, diag(CodeImport, problems.Error, err.Error(), project.FileName))
		}
	}
	return ds
}

func CheckSnapshot(p *project.Project, s *Snapshot, profile string, partial bool) []problems.Diagnostic {
	return append(Check(p, s, profile, partial), s.verifyProject(p)...)
}

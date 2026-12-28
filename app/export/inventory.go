package export

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
)

// AssetRecord lists logical bytes. Charge a shared block only once, to its first stable owner.
type AssetRecord struct {
	ID           string             `json:"id"`
	Source       string             `json:"source"`
	Kind         asset.ArtifactKind `json:"kind"`
	Bundle       string             `json:"bundle"`
	Importer     string             `json:"importer,omitempty"`
	Version      int                `json:"importerVersion,omitempty"`
	Input        string             `json:"inputHash,omitempty"`
	SourceSize   int64              `json:"sourceBytes,omitempty"`
	Prepared     int64              `json:"preparedBytes"`
	Stored       int64              `json:"storedBytes"`
	Charged      int64              `json:"chargedBytes"`
	Startup      int64              `json:"initialPayloadBytes"`
	Root         string             `json:"root,omitempty"`
	IncludedBy   []string           `json:"includedBy,omitempty"`
	Parents      []string           `json:"parents,omitempty"`
	Dependencies []string           `json:"dependencies,omitempty"`
}

type Footprint struct {
	Binary int64 `json:"binary"`
	Data   int64 `json:"data"`
	Other  int64 `json:"supportFiles"`
	Total  int64 `json:"total"`
}

func (c *Composition) inventory(j *job, idx *asset.Index, packages []packedFile) {
	metadata := map[ids.AssetID]pipeline.AssetInfo{}
	for _, a := range j.snap.assets {
		metadata[a.ID] = a
	}
	owners := map[ids.AssetID]bundle.InclusionReason{}
	for _, r := range c.Plan.Reasons {
		owners[r.AssetID] = r
	}
	rows := map[string]*AssetRecord{}
	idx.Each(func(e *asset.Entry) {
		a := metadata[e.ID]
		r := &AssetRecord{ID: e.ID.String(), Source: e.Source, Kind: e.Kind, Bundle: owners[e.ID].Bundle, Root: owners[e.ID].Root, IncludedBy: owners[e.ID].IncludedBy, Importer: a.Importer, Version: a.ImporterVersion, Input: a.InputHash, SourceSize: a.SourceSize}
		if reason := j.selection.kept[e.ID]; reason != "" {
			if r.Root == "" {
				r.Root = reason
			}
			if r.Bundle == "" {
				r.Bundle = "core"
			}
			r.IncludedBy = append(slices.Clone(r.IncludedBy), reason)
		}
		if r.Bundle == "" {
			r.Bundle = "compatibility"
		}
		for _, p := range owners[e.ID].Parents {
			r.Parents = append(r.Parents, p.String())
		}
		for _, d := range e.Deps {
			r.Dependencies = append(r.Dependencies, d.String())
		}
		slices.Sort(r.Dependencies)
		rows[r.ID] = r
	})
	var start map[string]bool
	for _, pak := range packages {
		if !j.t.Web() || !pak.web.Range {
			continue
		}
		if start == nil {
			start = map[string]bool{}
		}
		selected := map[[2]uint64]bool{}
		for _, r := range pak.web.Startup {
			selected[r] = true
		}
		for _, e := range pak.index.Entries {
			start[e.Path] = selected[[2]uint64{e.Offset, e.CompressedSize}]
		}
	}
	for i := range c.Blocks {
		b := &c.Blocks[i]
		b.Startup = j.t.Web() && (start == nil || start[b.Path])
		for k, id := range b.Owners {
			r := rows[id]
			r.Prepared += b.Prepared
			r.Stored += b.Physical
			if k == 0 {
				r.Charged += b.Physical
				if b.Startup {
					r.Startup += b.Physical
				}
			}
		}
	}
	for _, r := range rows {
		c.Assets = append(c.Assets, *r)
	}
	slices.SortFunc(c.Assets, func(a, b AssetRecord) int { return strings.Compare(a.ID, b.ID) })
}

// measure counts delivered files, including notices, web encodings and the export manifest. Reports are external.
func (j *job) measure() error {
	var result Footprint
	data := j.rel(j.l.data) + "/"
	err := filepath.WalkDir(j.out, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := j.ctx().Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("unexpected export entry")
		}
		n := info.Size()
		result.Total += n
		name := j.rel(p)
		switch {
		case name == j.rep.Binary:
			result.Binary += n
		case strings.HasPrefix(name, data) && dataFile(name[len(data):]):
			result.Data += n
		default:
			result.Other += n
		}
		return nil
	})
	if err != nil {
		return err
	}
	if result.Binary != j.rep.BinarySize || result.Data != j.rep.DataSize {
		return errors.New("on-disk sizes differ from the verified export plan")
	}
	j.rep.Output = &result
	return nil
}

// Web file lists and transfer encodings sit next to the game data but are accounted as support files.
func dataFile(rel string) bool {
	return rel == bundle.ManifestFile || strings.HasSuffix(rel, ".aepak") || strings.HasPrefix(rel, bundle.ArtifactsDir+"/") && !strings.HasSuffix(rel, ".br") && !strings.HasSuffix(rel, ".gz")
}

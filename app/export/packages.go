package export

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/pakfs"
)

type packedFile struct {
	id    string
	index *pakfs.Archive
	web   webFile
}

func groupsFor(d *bundle.Data, inputs []pakfs.InputFile, split bool) map[string][]pakfs.InputFile {
	if !split {
		return map[string][]pakfs.InputFile{"core": inputs}
	}
	plan := bundle.ProjectPlan(d.Index, d.Game.MainScene)
	locations := map[string]string{}
	for _, r := range plan.Reasons {
		e, _ := d.Index.Lookup(r.AssetID)
		for _, a := range e.Artifacts {
			key := strings.TrimPrefix(a.Path, bundle.Scheme+"://")
			old, group := locations[key], r.Bundle
			switch {
			case old == "core" || group == "core" || a.Kind == asset.ArtScript || a.Kind == asset.ArtShader:
				locations[key] = "core"
			case old != "" && old != group:
				locations[key] = "shared"
			default:
				locations[key] = group
			}
		}
	}
	groups := map[string][]pakfs.InputFile{}
	for _, item := range inputs {
		group := locations[item.Path]
		// A full-response server would otherwise download the whole movie to open the entry scene.
		if item.Kind == asset.ArtVideoPage && (group == "" || group == "core") {
			group = "shared"
		}
		if group == "" {
			group = "core"
		}
		groups[group] = append(groups[group], item)
	}
	return groups
}

func (j *job) writePackages(d *bundle.Data, inputs []pakfs.InputFile, ranged bool) ([]packedFile, int64, error) {
	groups := groupsFor(d, inputs, j.opt.Split)
	if len(groups) > bundle.MaxPackages {
		return nil, 0, errors.New("too many level packages for one build")
	}
	var keys []string
	for id := range groups {
		keys = append(keys, id)
	}
	slices.Sort(keys)
	var packages []packedFile
	var total int64
	budget := newStartupBudget()
	for _, key := range keys {
		if err := j.ctx().Err(); err != nil {
			return nil, 0, err
		}
		raw, err := pakfs.Build(groups[key])
		if err != nil {
			return nil, 0, err
		}
		pak, err := pakfs.OpenBytes(raw)
		if err != nil {
			return nil, 0, err
		}
		name := hex.EncodeToString(pak.TableHash[:]) + ".aepak"
		if err := os.WriteFile(filepath.Join(j.l.data, name), raw, 0644); err != nil {
			return nil, 0, err
		}
		size := int64(len(raw))
		total += size
		f := webFile{Path: name, Size: size, Range: ranged || j.opt.hasCatalog()}
		if j.t.Web() && f.Range {
			sum := sha256.Sum256(raw)
			f.SHA256 = hex.EncodeToString(sum[:])
			f.Startup = budget.ranges(d.Index, d.Game.MainScene, pak)
		}
		j.files = append(j.files, f)
		packages = append(packages, packedFile{key, pak, f})
		if j.opt.hasCatalog() {
			desc := bundle.Package{ID: key, Archive: name, Size: size, Table: pak.TableSize()}
			for _, e := range pak.Entries {
				desc.Paths = append(desc.Paths, e.Path)
			}
			d.Packages = append(d.Packages, desc)
		} else {
			d.Archive = name
		}
	}
	if j.opt.hasCatalog() {
		d.Generation = d.PackageGeneration()
		j.generation = d.Generation
	}
	return packages, total, nil
}

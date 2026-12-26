// Package tryassets prepares documentation resources at build time. Browser sessions decode AETB and use the ordinary loader; they never import sources.
package tryassets

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/animclip"
	"go.akarpov.ru/aego/asset/importers/animctrl"
	"go.akarpov.ru/aego/asset/importers/atlas"
	"go.akarpov.ru/aego/asset/importers/datafile"
	"go.akarpov.ru/aego/asset/importers/dialogue"
	"go.akarpov.ru/aego/asset/importers/fontface"
	"go.akarpov.ru/aego/asset/importers/localization"
	matimp "go.akarpov.ru/aego/asset/importers/material"
	"go.akarpov.ru/aego/asset/importers/obj"
	"go.akarpov.ru/aego/asset/importers/scenefile"
	"go.akarpov.ru/aego/asset/importers/sequence"
	shaderimp "go.akarpov.ru/aego/asset/importers/shader"
	teximp "go.akarpov.ru/aego/asset/importers/texture"
	"go.akarpov.ru/aego/asset/importers/tileset"
	"go.akarpov.ru/aego/asset/importers/uidoc"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/asset/trybundle"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/modules/tiles/tiledeps"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/render/shader"
	"go.akarpov.ru/aego/render/shaderx"
)

// Prepare imports a bounded source project copied to an isolated temporary directory. Existing .meta IDs are mandatory and the source tree is read-only.
func Prepare(source string) ([]byte, error) {
	root, err := filepath.Abs(source)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "aego-try-assets-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	hash := sha256.New()
	fmt.Fprintf(hash, "AETB=%d;pipeline=%d;texture=%d;atlas=%d;material=%d;shader=%d;include=%d;generator=%d;abi=%d\n", asset.TryArtifactsVersion, pipeline.PipelineVersion, teximp.Version, atlas.GroupVersion, matimp.Version, shaderimp.Version, shaderimp.IncludeVersion, shaderx.GeneratorVersion, shader.ABI)
	count, total := 0, 0
	err = filepath.WalkDir(root, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("try source cannot contain symlinks: %s", rel)
		}
		if entry.IsDir() {
			if rel != "." && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(tmp, rel), 0o755)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		count++
		if !info.Mode().IsRegular() || count > 256 || info.Size() > asset.MaxTryArtifactBytes {
			return fmt.Errorf("try source file budget exceeded: %s", rel)
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		total += len(data)
		if total > asset.MaxTryArtifactsBytes {
			return fmt.Errorf("try source byte budget exceeded")
		}
		if filepath.Ext(name) == ".ttf" || filepath.Ext(name) == ".otf" || filepath.Ext(name) == ".aefamily" {
			fmt.Fprintf(hash, "font=%d;", fontface.Importer{}.Version())
		}
		if filepath.Ext(name) == ".aeloc" {
			fmt.Fprintf(hash, "locales=%d;", localization.Importer{}.Version())
		}
		if filepath.Ext(name) == ".aesequence" {
			fmt.Fprintf(hash, "sequence=%d;", sequence.Importer{}.Version())
		}
		if filepath.Ext(name) == ".aedialogue" {
			fmt.Fprintf(hash, "dialogue=%d;", dialogue.Importer{}.Version())
		}
		if filepath.Ext(name) == ".aeui" {
			fmt.Fprintf(hash, "uidoc=%d;", uidoc.Importer{}.Version())
		}
		if filepath.Ext(name) == ".aetileset" {
			fmt.Fprintf(hash, "tileset=%d;", tileset.Version)
		}
		path := filepath.ToSlash(rel)
		var lengths [16]byte
		binary.LittleEndian.PutUint64(lengths[:8], uint64(len(path)))
		binary.LittleEndian.PutUint64(lengths[8:], uint64(len(data)))
		hash.Write(lengths[:])
		hash.Write([]byte(path))
		hash.Write(data)
		return os.WriteFile(filepath.Join(tmp, rel), data, 0o644)
	})
	if err != nil {
		return nil, err
	}
	p, err := project.Load(tmp)
	if err != nil {
		return nil, err
	}
	imps := pipeline.NewImporterRegistry()
	for _, imp := range []pipeline.Importer{animclip.New(), animctrl.New(), obj.New(), atlas.Wrap(teximp.New()), matimp.New(), shaderimp.New(), shaderimp.NewInclude(), tileset.New(), uidoc.Importer{}, dialogue.Importer{}, sequence.Importer{}, localization.Importer{}, fontface.Importer{}, datafile.NewData(), scenefile.NewScene().WithComponentDeps(tiledeps.CollectTilemapDependencies)} {
		if err := imps.Register(imp); err != nil {
			return nil, err
		}
	}
	pl, err := pipeline.Open(p, imps, log.Nop())
	if err != nil {
		return nil, err
	}
	defer pl.Close()
	pl.SetMetaMode(pipeline.MetaReadOnly)
	if _, _, err := pl.Scan(); err != nil {
		return nil, err
	}
	if issues, _ := pl.MetaIssues(); len(issues) > 0 {
		return nil, fmt.Errorf("try source metadata must be complete before preparation: %s", issues[0].Message())
	}
	batch, err := pl.ImportAll()
	if err != nil {
		return nil, err
	}
	if len(batch.Failed) > 0 {
		var messages []string
		for id, err := range batch.Failed {
			messages = append(messages, fmt.Sprintf("%s: %v", id, err))
		}
		slices.Sort(messages)
		return nil, fmt.Errorf("try source import failed: %s", strings.Join(messages, "; "))
	}
	if len(batch.Retry) > 0 {
		return nil, fmt.Errorf("try source import requires retry for %d assets", len(batch.Retry))
	}
	bundle := asset.TryArtifacts{}
	var buildErr error
	builtins := map[ids.AssetID]bool{}
	pl.Index().Each(func(entry *asset.Entry) {
		if buildErr != nil || entry.Kind == asset.ArtShaderInclude || entry.ID == p.MainScene {
			return
		}
		if entry.Missing || entry.Error != "" {
			buildErr = fmt.Errorf("try asset %s is unavailable: %s", entry.ID, entry.Error)
			return
		}
		if entry.Kind == asset.ArtScene {
			fmt.Fprintf(hash, "scene-importer=%d\n", scenefile.NewScene().Version())
		}
		if entry.Kind == asset.ArtAnim {
			fmt.Fprintf(hash, "animclip-importer=%d\n", animclip.Version)
		}
		if entry.Kind == asset.ArtCtrl {
			fmt.Fprintf(hash, "animctrl-importer=%d\n", animctrl.Version)
		}
		if entry.Kind == asset.ArtMesh {
			fmt.Fprintf(hash, "mesh-importer=%d\n", obj.New().Version())
		}
		if entry.Kind == asset.ArtData {
			fmt.Fprintf(hash, "data-importer=%d\n", datafile.NewData().Version())
		}
		out := asset.TryAsset{ID: entry.ID, Kind: entry.Kind, Name: entry.Name}
		for _, dep := range entry.Deps {
			if e, ok := pl.Index().Lookup(dep); ok && e.Kind == asset.ArtShaderInclude {
				continue
			}
			out.Deps = append(out.Deps, dep)
			if asset.IsBuiltin(dep) {
				builtins[dep] = true
			}
		}
		for _, artifact := range entry.Artifacts {
			data, err := pl.Artifacts().ReadFile(artifact.Path)
			if err != nil {
				buildErr = err
				return
			}
			out.Artifacts = append(out.Artifacts, asset.TryArtifact{Kind: artifact.Kind, Name: artifact.Name, Data: data})
		}
		bundle.Assets = append(bundle.Assets, out)
	})
	if buildErr != nil {
		return nil, buildErr
	}
	var builtinIDs []ids.AssetID
	for id := range builtins {
		builtinIDs = append(builtinIDs, id)
	}
	slices.SortFunc(builtinIDs, func(a, b ids.AssetID) int { return strings.Compare(a.String(), b.String()) })
	for _, id := range builtinIDs {
		hash.Write([]byte(id.String()))
		if data, ok := asset.BuiltinShader(id); ok {
			hash.Write(data)
		}
		if data, ok := asset.BuiltinMaterial(id); ok {
			hash.Write(data)
		}
	}
	copy(bundle.SourceHash[:], hash.Sum(nil))
	return trybundle.Encode(&bundle)
}

// Generate writes or verifies X.aetry next to X.assets.
func Generate(source string, check bool) (string, error) {
	if !strings.HasSuffix(source, ".assets") {
		return "", fmt.Errorf("try source project must end in .assets")
	}
	data, err := Prepare(source)
	if err != nil {
		return "", err
	}
	target := strings.TrimSuffix(source, ".assets") + ".aetry"
	if check {
		existing, err := os.ReadFile(target)
		if err != nil {
			return "", err
		}
		if !bytes.Equal(existing, data) {
			return "", fmt.Errorf("%s is stale; run gendocs -prepare-try %s", target, source)
		}
		return target, nil
	}
	return target, os.WriteFile(target, data, 0o644)
}

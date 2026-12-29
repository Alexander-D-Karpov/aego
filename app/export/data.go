package export

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/fontpack"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/pakfs"
)

const debugSection = "debug"

func setField(blocks []*aetext.Node, head, name string, v aetext.Value) []*aetext.Node {
	for _, b := range blocks {
		if b.Head != head {
			continue
		}
		for i := range b.Fields {
			if b.Fields[i].Name == name {
				b.Fields[i].Value = v
				return blocks
			}
		}
		b.Fields = append(b.Fields, aetext.Field{Name: name, Value: v})
		return blocks
	}
	return append(blocks, &aetext.Node{Head: head, Fields: []aetext.Field{{Name: name, Value: v}}})
}

func (j *job) game() bundle.Game {
	p := j.p
	g := bundle.Game{
		Name: p.Name, Module: p.Module, AppID: j.opt.Application.AppID, Version: GameVersion(p), MainScene: p.MainScene,
		Window: bundle.Window{Width: p.Window.Width, Height: p.Window.Height, Title: p.Window.Title, AllowRecording: p.Window.AllowRecording},
	}
	g.Defaults = j.defaults.Clone()
	for _, b := range p.Extra {
		g.Blocks = append(g.Blocks, b.Clone())
	}
	if j.profile == bundle.Release {
		g.Blocks = setField(g.Blocks, debugSection, "enabled", aetext.Bool(false))
	}
	return g
}

// A data-only check can prove a budget is too small before compiling a player.
func (j *job) checkDataBudget() error {
	dir, err := os.MkdirTemp("", "aego-data-check-")
	if err != nil {
		return fmt.Errorf("prepare data size check: %w", err)
	}
	defer os.RemoveAll(dir)
	stage := *j
	stage.out, stage.l = dir, layoutFor(j.t, dir, j.p)
	return stage.data()
}

func (j *job) data() error {
	art := filepath.Join(j.l.data, bundle.ArtifactsDir)
	packed := j.profile == bundle.Release
	dir := art
	if packed {
		dir = j.l.data
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errs.Wrap(err, errs.VFSIO, "cannot create the data directory")
	}
	idx := asset.NewIndex()
	sizes := map[string]*bundle.Size{}
	written := map[string]bool{}
	var inputs []pakfs.InputFile
	codec := pakfs.CodecFlate
	if j.opt.Stored {
		codec = pakfs.CodecStored
	}
	var names []string
	var total int64
	count := 0
	scenes := 0
	var failed error
	j.files = j.files[:0]
	entries := j.snap.idx.Entries()
	slices.SortFunc(entries, func(a, b *asset.Entry) int { return asset.CompareID(a.ID, b.ID) })
	add := func(e *asset.Entry) {
		if failed == nil {
			failed = j.ctx().Err()
		}
		if failed != nil || e.Missing || e.Error != "" || j.snap.exportSkip(e) || j.selection.excluded[e.ID] {
			return
		}
		if e.Kind == asset.ArtScene {
			scenes++
		}
		cp := *e
		cp.Artifacts = make([]asset.Artifact, 0, len(e.Artifacts))
		hasPrimary := false
		for _, a := range e.Artifacts {
			raw, err := j.snap.files.ReadFile(a.Path)
			if err != nil {
				failed = errs.Wrap(err, errs.AssetLoadFailed, "cannot read an artifact").With(log.F("asset", e.ID.String()), log.F("path", a.Path))
				return
			}
			if j.profile == bundle.Debug && a.Kind == asset.ArtScript && a.Name != "" {
				raw = j.debugScripts[a.Name]
				if len(raw) == 0 {
					failed = errs.New(errs.AssetBadArtifact, "missing debug image for "+a.Name)
					return
				}
			}
			if a.Kind == asset.ArtFont && !fontpack.IsProfile(raw) {
				_, notice, err := fontpack.Decode(raw)
				if err != nil {
					failed = err
					return
				}
				if len(notice) > 0 {
					dir := filepath.Join(j.out, "licenses")
					if failed = os.MkdirAll(dir, 0755); failed != nil {
						return
					}
					if failed = os.WriteFile(filepath.Join(dir, "font-"+e.ID.String()+".txt"), notice, 0644); failed != nil {
						return
					}
				}
			}
			sum := sha256.Sum256(raw)
			name := hex.EncodeToString(sum[:12]) + "." + string(a.Kind)
			kind := string(a.Kind)
			s := sizes[kind]
			if s == nil {
				s = &bundle.Size{Kind: kind}
				sizes[kind] = s
			}
			s.Count++
			primary := !hasPrimary && e.Kind == a.Kind
			hasPrimary = hasPrimary || primary
			if !written[name] {
				path := bundle.ArtifactsDir + "/" + name
				if packed {
					if len(inputs) >= pakfs.MaxEntries || len(raw) > pakfs.MaxEntryBytes || total+int64(len(raw)) > pakfs.MaxTotalUncompressed {
						failed = errs.New(errs.AssetBadArtifact, "release exceeds aepak capacity")
						return
					}
					// The index retains every asset-to-artifact mapping, including aliases.
					var owner ids.AssetID
					if primary {
						owner = e.ID
					}
					inputs = append(inputs, pakfs.InputFile{Path: path, AssetID: owner, Kind: a.Kind, Codec: codec, Data: raw, Deps: e.Deps})
				} else if err := os.WriteFile(filepath.Join(art, name), raw, 0o644); err != nil {
					failed = errs.Wrap(err, errs.VFSIO, "cannot write an artifact").With(log.F("path", name))
					return
				}
				written[name] = true
				names = append(names, name)
				if !packed {
					j.files = append(j.files, webFile{Path: path, Size: int64(len(raw))})
				}
				s.Bytes += int64(len(raw))
				total += int64(len(raw))
			}
			count++
			cp.Artifacts = append(cp.Artifacts, asset.Artifact{
				Kind: a.Kind, Name: a.Name, Path: bundle.ArtifactPath(name),
				Hash: hex.EncodeToString(sum[:8]), Size: int64(len(raw)),
			})
		}
		idx.Put(cp)
	}
	for _, e := range entries {
		add(e)
		if failed != nil {
			return failed
		}
	}
	if failed != nil {
		return failed
	}
	idx.Sort()
	d := &bundle.Data{Engine: engine.Version, Profile: j.profile, Target: j.t.String(), Game: j.game(), Index: idx}
	var packages []packedFile
	if packed {
		var err error
		packages, total, err = j.writePackages(d, inputs, scenes > 1 || sizes[string(asset.ArtVideoPage)] != nil)
		if err != nil {
			return err
		}
	}
	raw, err := bundle.EncodeData(d)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(j.l.data, bundle.ManifestFile), raw, 0o644); err != nil {
		return errs.Wrap(err, errs.VFSIO, "cannot write the data manifest")
	}
	if j.opt.hasCatalog() {
		catalog, err := content.Inspect(j.ctx(), j.l.data)
		if err != nil {
			return err
		}
		if j.t.Web() {
			j.offline = offlineGame(d)
			// Retain the packaged entry boundaries for offline updates only.
			blocks := make(map[string][]content.Block, len(catalog.Files))
			for _, file := range catalog.Files {
				blocks[file.Path] = file.Blocks
			}
			for i, file := range j.files {
				j.files[i].Blocks = blocks[file.Path]
			}
		}
		plan, err := json.Marshal(catalog)
		if err != nil {
			return err
		}
		if len(plan) > bundle.MaxManifestBytes {
			return errs.New(errs.AssetBadArtifact, "content catalog exceeds size limit")
		}
		if err = os.WriteFile(filepath.Join(j.l.data, content.CatalogFile), plan, 0644); err != nil {
			return err
		}
	}
	j.manifestSize = int64(len(raw))
	j.rep.Layout, err = composition(idx, j.p.MainScene, packages, j.manifestSize, total)
	if err != nil {
		return err
	}
	j.rep.Layout.inventory(j, idx, packages)
	slices.Sort(names)
	slices.SortFunc(j.files, func(a, b webFile) int { return strings.Compare(a.Path, b.Path) })
	h := sha256.New()
	h.Write([]byte(strings.Join(names, "\n")))
	h.Write(raw)
	j.rep.Hash = hex.EncodeToString(h.Sum(nil))
	j.rep.DataSize = total + int64(len(raw))
	j.rep.Artifacts = count
	j.rep.Data = j.rep.Data[:0]
	for _, s := range sizes {
		j.rep.Data = append(j.rep.Data, *s)
	}
	slices.SortFunc(j.rep.Data, func(a, b bundle.Size) int {
		switch {
		case a.Bytes > b.Bytes:
			return -1
		case a.Bytes < b.Bytes:
			return 1
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	return nil
}

func (j *job) manifest() error {
	p := j.p
	libs := j.libs()
	digest, err := buildSeal(j.ctx(), j.out, true)
	if err != nil {
		return err
	}
	x := &bundle.Export{Payload: hex.EncodeToString(digest[:]),
		Engine: engine.Version, Game: p.Name, GameVersion: GameVersion(p), Module: p.Module, AppID: j.opt.Application.AppID,
		Target: j.t.String(), Profile: j.profile, Binary: j.rep.Binary, BinarySize: j.rep.BinarySize, BinaryGzip: j.rep.BinaryGzip,
		StartScene: p.MainScene, Modules: j.rep.Modules, Libs: libs, Data: j.rep.Data,
		DataSize: j.rep.DataSize, Artifacts: j.rep.Artifacts, Hash: j.rep.Hash,
		BuildMillis: time.Since(j.start).Milliseconds(), Time: time.Now().UTC().Format(time.RFC3339),
	}
	if err := os.WriteFile(filepath.Join(j.out, bundle.ExportFile), bundle.EncodeExport(x), 0o644); err != nil {
		return errs.Wrap(err, errs.VFSIO, "cannot write the export manifest")
	}
	return nil
}

func (j *job) sdlLicense() string {
	cands, _ := filepath.Glob(filepath.Join(j.opt.Engine, ".cache", "build", "sdl-*", "src", "LICENSE.txt"))
	cands = append(cands, filepath.Join(j.opt.Engine, ".cache", "native", j.t.OS+"_"+j.t.Arch, "share", "licenses", "SDL3", "LICENSE.txt"), filepath.Join(j.opt.Engine, "third_party", "sdl", "LICENSE.txt"))
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// goLicense also handles distributions that install Go under <prefix>/lib/go but place its license in <prefix>/share/licenses/go instead of GOROOT.
func goLicense(root string) string {
	candidates := []string{filepath.Join(root, "LICENSE")}
	if filepath.Base(filepath.Dir(root)) == "lib" {
		prefix := filepath.Dir(filepath.Dir(root))
		candidates = append(candidates, filepath.Join(prefix, "share", "licenses", "go", "LICENSE"))
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

func (j *job) license(lib bundle.Lib, src, name string) bundle.Lib {
	if src == "" {
		return lib
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return lib
	}
	dst := filepath.Join(j.out, "licenses", name)
	if os.MkdirAll(filepath.Dir(dst), 0o755) == nil && os.WriteFile(dst, data, 0o644) == nil {
		lib.License = "licenses/" + name
	}
	return lib
}

func (j *job) libs() []bundle.Lib {
	vorbis := j.license(bundle.Lib{Name: "oggvorbis", Link: "static"}, filepath.Join(j.opt.Engine, "modules", "audio", "core", "codec", "vorbis", "internal", "oggvorbis", "LICENSE"), "oggvorbis.txt")
	var host bundle.Lib
	if j.t.Web() {
		host = j.license(bundle.Lib{Name: "Go wasm_exec.js", Link: "script", File: webExec}, goLicense(j.goroot), "Go.txt")
	} else {
		host = j.license(bundle.Lib{Name: "SDL3", Link: "static"}, j.sdlLicense(), "SDL3.txt")
	}
	libs := []bundle.Lib{host, vorbis}
	root := filepath.Join(j.opt.Engine, "render", "text", "internal", "typelib")
	for _, notice := range []struct{ name, path, file string }{
		{"go-text", "typesetting/LICENSE", "go-text.txt"},
		{"HarfBuzz", "typesetting/harfbuzz/LICENSE", "harfbuzz.txt"},
		{"Unicode", "Unicode.txt", "Unicode.txt"},
		{"x/image", "ximage/LICENSE", "x-image.txt"},
		{"x/image patent grant", "ximage/PATENTS", "x-image-patents.txt"},
	} {
		libs = append(libs, j.license(bundle.Lib{Name: notice.name, Link: "static"}, filepath.Join(root, notice.path), notice.file))
	}
	return libs
}

// Prefetch the entry scene and its dependencies without crossing another scene boundary.
type startupBudget struct {
	count int
	bytes uint64
}

func newStartupBudget() startupBudget { return startupBudget{2048, 32 << 20} }

func (b *startupBudget) ranges(idx *asset.Index, start ids.AssetID, pak *pakfs.Archive) [][2]uint64 {
	if b.count == 0 || b.bytes == 0 {
		return nil
	}
	seen := map[ids.AssetID]bool{start: true}
	paths := map[string]bool{}
	queue := []ids.AssetID{start}
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		e, ok := idx.Lookup(id)
		if !ok || (e.Kind == asset.ArtScene && id != start) {
			continue
		}
		for _, dep := range e.Deps {
			if !seen[dep] {
				seen[dep] = true
				queue = append(queue, dep)
			}
		}
		for _, a := range e.Artifacts {
			if a.Kind == asset.ArtVideoPage {
				continue
			}
			paths[strings.TrimPrefix(a.Path, bundle.Scheme+"://")] = true
		}
	}
	idx.Each(func(e *asset.Entry) {
		if e.Kind == asset.ArtLocales || e.Kind == asset.ArtScript {
			for _, a := range e.Artifacts {
				paths[strings.TrimPrefix(a.Path, bundle.Scheme+"://")] = true
			}
		}
	})
	var result [][2]uint64

	for _, e := range pak.Entries {
		if !paths[e.Path] || e.CompressedSize == 0 || e.CompressedSize > b.bytes {
			continue
		}
		b.bytes -= e.CompressedSize
		b.count--
		result = append(result, [2]uint64{e.Offset, e.CompressedSize})
		if b.count == 0 {
			break
		}
	}
	return result
}

package export

import (
	"crypto/sha256"
	"strings"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/app/export/icon"
	"go.akarpov.ru/aego/asset"
	scriptImporter "go.akarpov.ru/aego/asset/importers/script"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/modules/audio"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/modules/particles"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/render/mesh"
	"go.akarpov.ru/aego/render/texture"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/script/bind"
)

const (
	CodeStartScene = "EXP001"
	CodeScripts    = "EXP002"
	CodeImport     = "EXP003"
	CodeMissing    = "EXP004"
	CodeIcon       = "EXP005"
	CodeMeta       = "EXP006"
	CodeScene      = "EXP007"
	CodeUnknown    = "EXP008"
	CodeInternal   = "EXP009"
	CodeTarget     = "EXP017"
	CodeBudget     = "EXP018"
)

func diag(code string, sev problems.Severity, msg, file string) problems.Diagnostic {
	return problems.Diagnostic{
		Owner: Owner, Code: code, Severity: sev, Message: msg,
		Subject:    problems.Subject{Kind: problems.SubjectFile, File: file},
		BlocksPlay: sev == problems.Error,
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func Blocking(ds []problems.Diagnostic) int {
	n := 0
	for _, d := range ds {
		if d.Severity == problems.Error {
			n++
		}
	}
	return n
}

func resolves(idx *asset.Index, id ids.AssetID) bool {
	if _, ok := asset.LookupBuiltin(id); ok {
		return true
	}
	e, ok := idx.Lookup(id)
	return ok && !e.Missing
}

func Check(p *project.Project, s *Snapshot, profile string, partial bool) []problems.Diagnostic {
	if project.CheckOnlyProfile(profile) {
		j := &job{p: p, snap: s, profile: profile, native: partial, rep: &Report{}}
		j.rep.Modules = j.modules()
		return append(checkInputs(p, s, profile, partial, j), j.checkResources()...)
	}
	return checkInputs(p, s, profile, partial, nil)
}

func checkInputs(p *project.Project, s *Snapshot, profile string, partial bool, build *job) []problems.Diagnostic {
	var out []problems.Diagnostic
	out = append(out, s.capture...)
	out = append(out, checkMaterialSources(s)...)
	out = append(out, checkMaterialArtifacts(s)...)
	out = append(out, checkNormalAssociations(s)...)
	out = append(out, checkPresetSources(s)...)
	if project.CheckOnlyProfile(profile) {
		profile = bundle.Release
	}
	seen := map[string]bool{}
	for _, a := range s.assets {
		switch {
		case a.Error == "":
		case a.Importer == scriptImporter.ImporterID:
			if !seen[a.Error] {
				seen[a.Error] = true
				out = append(out, diag(CodeScripts, problems.Error, "scripts do not compile: "+firstLine(a.Error), a.Path))
			}
		default:
			out = append(out, diag(CodeImport, problems.Error, "import failed: "+firstLine(a.Error), a.Path))
		}
	}
	for _, is := range s.issues {
		if is.Kind == pipeline.MetaDuplicate || is.Kind == pipeline.MetaInvalid {
			path := is.Path
			if is.Kind == pipeline.MetaDuplicate {
				path += pipeline.MetaSuffix
			}
			out = append(out, diag(CodeMeta, problems.Error, is.Message(), path))
		}
	}
	switch e, ok := s.idx.Lookup(p.MainScene); {
	case p.MainScene.IsZero():
		out = append(out, diag(CodeStartScene, problems.Error, "project.aego names no mainScene", project.FileName))
	case !ok || e.Missing || e.Kind != asset.ArtScene:
		out = append(out, diag(CodeStartScene, problems.Error, "the start scene "+p.MainScene.String()+" is not an imported scene", project.FileName))
	}
	sev := problems.Warning
	if profile == bundle.Release {
		sev = problems.Error
	}
	s.idx.Each(func(e *asset.Entry) {
		if e.Missing || s.exportSkip(e) {
			return
		}
		if (e.Kind == asset.ArtDialogue || e.Kind == asset.ArtSequence || e.Kind == asset.ArtVideo || e.Kind == asset.ArtUIDocument || e.Kind == asset.ArtLocales) && profile == bundle.Release {
			if err := (&resolver{s: s}).verifyCurrentDependencies(e.ID); err != nil {
				code, prefix := gameui.CodeDocument, "cannot verify the current UI resource: "
				if e.Kind == asset.ArtVideo {
					code, prefix = asset.CodeVideo, "cannot verify the current video: "
				}
				if e.Kind == asset.ArtSequence {
					code, prefix = asset.CodeSequence, "cannot verify the current sequence: "
				}
				if e.Kind == asset.ArtDialogue {
					code, prefix = asset.CodeDialogue, "cannot verify the current dialogue: "
				}
				out = append(out, diag(code, problems.Error, prefix+err.Error(), e.Source))
			}
		}
		for _, d := range e.Deps {
			if !resolves(s.idx, d) {
				out = append(out, diag(CodeMissing, sev, e.Source+" references a missing asset "+d.String(), e.Source))
			}
		}
	})
	if _, err := asset.ProjectCatalog(&resolver{s: s}); err != nil {
		out = append(out, diag(CodeImport, problems.Error, err.Error(), project.FileName))
	}
	if p.Icon != "" {
		if data, err := icon.ReadProjectPNG(p.Root, p.Icon); err != nil {
			out = append(out, diag(CodeIcon, problems.Error, err.Error(), project.FileName))
		} else if img, err := icon.Decode(data, p.Icon); err != nil {
			out = append(out, diag(CodeIcon, problems.Error, err.Error(), project.FileName))
		} else if build != nil {
			build.iconHash = sha256.Sum256(data)
			build.icon = img
		}
	}
	return append(out, validateBuild(p, s, partial, build)...)
}

func validate(p *project.Project, s *Snapshot, partial bool) []problems.Diagnostic {
	return validateBuild(p, s, partial, nil)
}

func validateBuild(p *project.Project, s *Snapshot, partial bool, build *job) []problems.Diagnostic {
	internal := func(err error) []problems.Diagnostic {
		return []problems.Diagnostic{diag(CodeInternal, problems.Error, "cannot run the asset checks: "+err.Error(), "")}
	}
	types, err := assembly.NewTypes()
	if err != nil {
		return internal(err)
	}
	bindings := bind.New()
	man, err := builtin.Runtime().Load(types, bindings, assembly.Options{})
	if err != nil {
		return internal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		return internal(err)
	}
	mods, err := publishScriptSchemas(s, types.Schema(), bindings.Surface())
	if err != nil {
		return []problems.Diagnostic{diag(CodeScripts, problems.Error, "cannot load the compiled script schemas: "+firstLine(err.Error()), "")}
	}
	sections, err := man.LoadSections(p.Block, project.CoreBlocks...)
	if err != nil {
		return []problems.Diagnostic{diag(CodeImport, problems.Error, firstLine(err.Error()), project.FileName)}
	}
	if build != nil {
		if err := build.projectDefaults(man, sections); err != nil {
			return []problems.Diagnostic{diag(CodeImport, problems.Error, err.Error(), project.FileName)}
		}
	}
	cfg, ok := module.SectionValue[audio.MixSettings](sections, audio.RoutingID)
	if !ok {
		return []problems.Diagnostic{diag(CodeInternal, problems.Error, "missing mixer settings", project.FileName)}
	}
	res := &resolver{s: s}
	routing := audioRouting{names: cfg.Names(), settings: cfg, lib: data.NewLibrary(types.Schema(), res)}
	out := man.ValidateAssets(types.Schema(), s, partial, nil)
	if build != nil {
		out = append(out, build.selectPrefabs(mods)...)
		if build.profile == bundle.Debug {
			if err := build.prepareDebug(mods); err != nil {
				out = append(out, diag(CodeScripts, problems.Error, err.Error(), ""))
			}
		}
	} else {
		out = append(out, checkPrefabCalls(mods, asset.PrefabPaths(s.idx), nil, false, nil)...)
	}
	checkedParticles := make(map[ids.AssetID]bool)
	s.idx.Each(func(e *asset.Entry) {
		if !e.Missing && e.Error == "" && (e.Kind == asset.ArtData || e.Kind == asset.ArtAudio) {
			out = routing.checkAsset(res, e, out)
			return
		}
		if e.Missing || e.Error != "" || (e.Kind != asset.ArtScene && e.Kind != asset.ArtPrefab && (e.Kind != asset.ArtPreset || s.exportSkip(e))) {
			return
		}
		src, ok := res.blob(e.ID, e.Kind)
		if !ok {
			out = append(out, diag(CodeScene, problems.Error, e.Source+" has no "+string(e.Kind)+" artifact", e.Source))
			return
		}
		if e.Kind == asset.ArtPreset {
			if _, err := particles.ReadPreset(types, res, src); err != nil {
				out = append(out, diag(CodeScene, problems.Error, e.Source+": "+firstLine(err.Error()), e.Source))
				return
			}
		}
		sc, rep, err := sceneio.Load(src, e.Source, types, res, sceneio.LoadOptions{KeepIDs: true, CheckLiterals: true})
		if err != nil {
			out = append(out, diag(CodeScene, problems.Error, e.Source+" cannot be loaded: "+firstLine(err.Error()), e.Source))
			return
		}
		if s.current != nil {
			out = append(out, res.checkParticleInputs(sc, e.Source, checkedParticles)...)
		}
		if build != nil && build.profile == project.BuildServer && !build.selection.excluded[e.ID] {
			out = append(out, build.checkServerScene(sc, e.Source)...)
		}
		out = routing.checkScene(sc, e.Source, out)
		for _, d := range module.ValidateScene(sc, nil) {
			if d.Subject.File == "" {
				d.Subject.File = e.Source
			}
			out = append(out, d)
		}
		if partial {
			return
		}
		for _, u := range rep.Unknown {
			out = append(out, diag(CodeUnknown, problems.Warning, e.Source+" uses "+u+", which no module registers; it is kept but does nothing", e.Source))
		}
	})
	return out
}

type resolver struct {
	s *Snapshot
}

func (r *resolver) blob(id ids.AssetID, kind asset.ArtifactKind) ([]byte, bool) {
	e, ok := r.s.idx.Lookup(id)
	if !ok || e.Missing || e.Kind != kind {
		return nil, false
	}
	a, ok := e.Artifact(kind)
	if !ok {
		return nil, false
	}
	data, err := r.s.files.ReadFile(a.Path)
	return data, err == nil
}

func (r *resolver) Texture(ids.AssetID) (texture.Region, bool) {
	return texture.Region{}, false
}

func (r *resolver) Mesh(ids.AssetID) (*mesh.Mesh, bool) {
	return nil, false
}

func (r *resolver) Scene(id ids.AssetID) ([]byte, bool) {
	return r.blob(id, asset.ArtScene)
}

func (r *resolver) Prefab(id ids.AssetID) ([]byte, bool) {
	return r.blob(id, asset.ArtPrefab)
}

func (r *resolver) FontData(id ids.AssetID) ([]byte, bool) { return r.blob(id, asset.ArtFont) }

func (r *resolver) Index() *asset.Index                      { return r.s.idx }
func (r *resolver) LocaleData(id ids.AssetID) ([]byte, bool) { return r.blob(id, asset.ArtLocales) }
func (r *resolver) Dialogue(id ids.AssetID) ([]byte, bool)   { return r.blob(id, asset.ArtDialogue) }
func (r *resolver) Anim(id ids.AssetID) ([]byte, bool)       { return r.blob(id, asset.ArtAnim) }
func (r *resolver) Sequence(id ids.AssetID) ([]byte, bool)   { return r.blob(id, asset.ArtSequence) }
func (r *resolver) UIDocument(id ids.AssetID) ([]byte, bool) { return r.blob(id, asset.ArtUIDocument) }

func (r *resolver) TileSet(id ids.AssetID) ([]byte, bool) {
	return r.blob(id, asset.ArtTileSet)
}

func (r *resolver) Generation() uint32 {
	return 1
}

func (r *resolver) Subscribe(func(asset.Reloaded)) func() {
	return func() {}
}

var _ asset.Resolver = (*resolver)(nil)
var _ asset.TileSetSource = (*resolver)(nil)

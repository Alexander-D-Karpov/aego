package export

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/refs"
	"go.akarpov.ru/aego/script/bytecode"
)

type PrefabDecision struct {
	ID       string `json:"id"`
	Source   string `json:"source"`
	Prepared int64  `json:"preparedBytes"`
	Reason   string `json:"reason"`
	Excluded bool   `json:"excluded,omitempty"`
}

type prefabSelection struct {
	kept     map[ids.AssetID]string
	excluded map[ids.AssetID]bool
}

func inFolder(name string, dirs []string) bool {
	for _, dir := range dirs {
		if dir == name || strings.HasPrefix(name, dir+"/") {
			return true
		}
	}
	return false
}

// Only discard independent prefabs. Unknown module inputs, native lookups and referenced children stay intact.
func (j *job) selectPrefabs(mods []*bytecode.Module) []problems.Diagnostic {
	folders, err := project.ParsePrefabFolders(j.opt.PrefabFolders)
	if err != nil {
		return []problems.Diagnostic{diag(CodeMeta, problems.Error, err.Error(), project.FileName)}
	}
	idx := j.snap.idx
	paths := asset.PrefabPaths(idx)
	kept := map[ids.AssetID]string{}
	j.selection = prefabSelection{kept: kept, excluded: map[ids.AssetID]bool{}}
	out := checkPrefabCalls(mods, paths, folders, j.opt.TrimPrefabs, kept)
	roots := &aetext.Node{Blocks: slices.Clone(j.p.Extra)}
	if j.defaults != nil {
		roots.Blocks = append(roots.Blocks, j.defaults)
	}
	for id := range refs.DocumentLinks(roots) {
		if e, ok := idx.Lookup(id); ok && e.Kind == asset.ArtPrefab && kept[id] == "" {
			kept[id] = "project"
		}
	}
	idx.Each(func(e *asset.Entry) {
		if e.Missing || j.snap.exportSkip(e) {
			return
		}
		for _, d := range e.Deps {
			if target, ok := idx.Lookup(d); ok && target.Kind == asset.ArtPrefab && kept[d] == "" {
				kept[d] = "referenced"
			}
		}
	})
	entries := idx.Entries()
	slices.SortFunc(entries, func(a, b *asset.Entry) int { return asset.CompareID(a.ID, b.ID) })
	for _, e := range entries {
		if e.Kind != asset.ArtPrefab || e.Missing || e.Error != "" {
			continue
		}
		if paths[e.Source] != e.ID {
			if j.opt.TrimPrefabs {
				out = append(out, diag(CodeMeta, problems.Error, "missing, ambiguous or unsupported prefab path "+e.Source, e.Source))
			}
			continue
		}
		reason := kept[e.ID]
		if reason == "" {
			switch {
			case inFolder(e.Source, folders):
				reason = "declared folder"
			case !j.opt.TrimPrefabs:
				reason = "compatibility"
			case j.native:
				reason = "native lookup"
			default:
				reason = "no incoming references or declared lookups"
				j.selection.excluded[e.ID] = true
			}
		}
		if !j.selection.excluded[e.ID] && reason != "compatibility" && reason != "referenced" {
			kept[e.ID] = reason
		}
		row := PrefabDecision{ID: e.ID.String(), Source: e.Source, Reason: reason, Excluded: j.selection.excluded[e.ID]}
		for _, a := range e.Artifacts {
			row.Prepared += a.Size
		}
		j.rep.Prefabs = append(j.rep.Prefabs, row)
	}
	return out
}

func checkPrefabCalls(mods []*bytecode.Module, paths map[string]ids.AssetID, dirs []string, strict bool, keep map[ids.AssetID]string) []problems.Diagnostic {
	var out []problems.Diagnostic
	for _, m := range mods {
		for i := range m.Functions {
			f := &m.Functions[i]
			for pc, in := range f.Code {
				if in.Op() != bytecode.CALLH || int(in.Bx()) >= len(m.Imports) {
					continue
				}
				imp := m.Imports[in.Bx()]
				if imp.Module != "aego/scene" || imp.Name != "PrefabOr" {
					continue
				}
				issue := func(msg string) {
					d := diag(CodeMissing, problems.Error, "scene.PrefabOr: "+msg, f.File)
					d.Subject.Line = f.Line(pc)
					out = append(out, d)
				}
				folder, fallback := prefabLiterals(f, pc)
				if !ids.PrefabDirectory(folder) || !ids.PrefabPath(fallback) {
					issue("use literal project paths for the folder and required fallback .aeprefab")
					continue
				}
				id := paths[fallback]
				if id.IsZero() {
					issue(fmt.Sprintf("required fallback %q is missing or ambiguous", fallback))
				} else if keep != nil {
					keep[id] = "script fallback"
				}
				if strict && !inFolder(folder, dirs) {
					issue(fmt.Sprintf("declare %q in the build preset or --prefab-folders before trimming", folder))
				}
			}
		}
	}
	return out
}

// The compiler emits the two literal arguments into consecutive slots immediately before CALLH.
func prefabLiterals(f *bytecode.Function, pc int) (string, string) {
	if pc < 2 {
		return "", ""
	}
	var values [2]string
	for i, load := range f.Code[pc-2 : pc] {
		if load.Op() != bytecode.LOADK || int(load.A()) != int(f.Code[pc].A())+i+1 || int(load.Bx()) >= len(f.Consts) {
			return "", ""
		}
		c := f.Consts[load.Bx()]
		if c.Kind != bytecode.KString {
			return "", ""
		}
		values[i] = c.Str
	}
	return values[0], values[1]
}

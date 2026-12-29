package refs

import (
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/scene/mutate"
)

var (
	vAsset = aetext.AssetRef("").Kind
	vNode  = aetext.NodeRef("").Kind
)

type Source interface {
	Assets() []pipeline.AssetInfo
	Entry(id ids.AssetID) (asset.Entry, bool)
	PathOf(id ids.AssetID) (string, bool)
	Lookup(path string) (ids.AssetID, bool)
	Grave(id ids.AssetID) (pipeline.Grave, bool)
	Abs(rel string) string
	SourceBytes(rel string) ([]byte, error)
}

type Ref struct {
	Asset   ids.AssetID
	Path    string
	Kind    asset.ArtifactKind
	Project bool
}

type Place struct {
	Node     ids.NodeID
	Path     string
	Owner    string
	Field    string
	Language string
	Pos      aetext.Pos
}

func (p Place) String() string {
	var parts []string
	for _, s := range []string{p.Path, p.Owner, p.Language, p.Field} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " · ")
}

type Hit struct {
	Ref    Ref
	Places []Place
	Err    error
}

func Token(id ids.AssetID) []byte {
	return []byte(mutate.FormatValue(aetext.AssetRef(id.String())))
}

func Sort(list []Ref) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Project != list[j].Project {
			return list[i].Project
		}
		return list[i].Path < list[j].Path
	})
}

func Referrers(p *project.Project, src Source, target ids.AssetID) []Ref {
	var out []Ref
	if p != nil && !target.IsZero() {
		for _, id := range p.StartupScenes {
			if id == target {
				out = append(out, Ref{Project: true, Path: project.FileName})
				break
			}
		}
	}
	if src == nil {
		return out
	}
	for _, a := range src.Assets() {
		if a.ID == target {
			continue
		}
		if e, ok := src.Entry(a.ID); ok && slices.Contains(e.Deps, target) {
			out = append(out, Ref{Asset: a.ID, Path: a.Path, Kind: a.Kind})
		}
	}
	Sort(out)
	return out
}

func Places(data []byte, name string, target ids.AssetID) ([]Place, error) {
	var out []Place
	want := target.String()
	err := sourceLinks(data, name, func(value string, p Place) {
		if value == want {
			out = append(out, p)
		}
	})
	return out, err
}

func ProjectHit(p *project.Project, r Ref, target ids.AssetID) Hit {
	h := Hit{Ref: r}
	for owner, id := range p.StartupScenes {
		if id != target {
			continue
		}
		place := Place{Field: "mainScene"}
		if owner != "" {
			b, _ := p.BuildPreset(owner)
			place.Owner = b.Name
		}
		h.Places = append(h.Places, place)
	}
	return h
}

func FileHit(src Source, r Ref, target ids.AssetID) Hit {
	h := Hit{Ref: r}
	data, err := src.SourceBytes(r.Path)
	if err != nil {
		h.Err = err
		return h
	}
	h.Places, h.Err = Places(data, r.Path, target)
	return h
}

func Find(p *project.Project, src Source, target ids.AssetID) []Hit {
	var out []Hit
	for _, r := range Referrers(p, src, target) {
		if r.Project {
			out = append(out, ProjectHit(p, r, target))
		} else {
			out = append(out, FileHit(src, r, target))
		}
	}
	return out
}

func sourceLimits() aetext.Limits {
	return aetext.Limits{MaxDepth: 512, MaxItems: 1 << 22}
}

func parseSource(data []byte, name string) (*aetext.Node, error) {
	return aetext.ParseLimited(data, name, sourceLimits())
}

// Links preserves all independent reasons for an edge, including indices inside lists.
func Links(data []byte, name string) (map[ids.AssetID][]Place, error) {
	out := map[ids.AssetID][]Place{}
	err := sourceLinks(data, name, func(value string, p Place) {
		if id, err := ids.ParseAssetID(value); err == nil && !id.IsZero() {
			out[id] = append(out[id], p)
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func sourceLinks(data []byte, name string, emit func(string, Place)) error {
	doc, positions, err := aetext.ParseAssetLocations(data, name, sourceLimits())
	if err != nil {
		return err
	}
	walkPlaces(doc, vAsset, func(value string, p Place) {
		if list := positions[value]; len(list) > 0 {
			p.Pos = list[0]
			positions[value] = list[1:]
		}
		emit(value, p)
	})
	return nil
}

func DocumentLinks(doc *aetext.Node) map[ids.AssetID][]Place {
	out := map[ids.AssetID][]Place{}
	walkPlaces(doc, vAsset, func(value string, pl Place) {
		if id, err := ids.ParseAssetID(value); err == nil && !id.IsZero() {
			out[id] = append(out[id], pl)
		}
	})
	return out
}

func textPlaces(doc *aetext.Node, kind aetext.ValueKind, target string) []Place {
	var out []Place
	walkPlaces(doc, kind, func(value string, pl Place) {
		if value == target {
			out = append(out, pl)
		}
	})
	return out
}

func walkPlaces(doc *aetext.Node, kind aetext.ValueKind, emit func(string, Place)) {
	var visit func(n *aetext.Node, pl Place)
	var value func(v aetext.Value, field string, pl Place)
	value = func(v aetext.Value, field string, pl Place) {
		switch {
		case v.Kind == kind:
			pl.Field = field
			emit(v.Str, pl)
		case v.Kind == aetext.VList:
			for i, it := range v.List {
				value(it, field+"["+strconv.Itoa(i)+"]", pl)
			}
		case v.Kind == aetext.VStruct:
			if kind == vAsset {
				for _, f := range v.Obj {
					if f.Name == "language" && f.Value.Str != "" {
						pl.Language = f.Value.Str
						break
					}
				}
			}
			for _, f := range v.Obj {
				pl.Pos = f.Pos
				value(f.Value, field+"."+f.Name, pl)
			}
		}
	}
	visit = func(n *aetext.Node, pl Place) {
		switch n.Head {
		case "node":
			if id, err := ids.ParseNodeID(n.Label); err == nil {
				pl.Node = id
			}
			name := n.Label
			if v, ok := n.Attr("name"); ok {
				name = v.Str
			}
			pl.Path = path.Join(pl.Path, name)
			pl.Owner = ""
		case "component", "script":
			pl.Owner = n.Label
		case "override":
			if v, ok := n.Attr("prop"); ok {
				pl.Owner = v.Str
			}
		default:
			if n != doc && kind == vAsset && pl.Node.IsZero() {
				label := n.Label
				id, ok := n.Attr("id")
				if !ok {
					id, _ = n.Field("id")
				}
				if label == "" {
					label = id.Str
				} else if id.Str != "" && label != id.Str {
					label += " (" + id.Str + ")"
				}
				if label != "" {
					pl.Owner = label
				}
			}
		}
		for _, f := range n.Attrs {
			pl.Pos = f.Pos
			value(f.Value, f.Name, pl)
		}
		for _, f := range n.Fields {
			pl.Pos = f.Pos
			value(f.Value, f.Name, pl)
		}
		for _, b := range n.Blocks {
			visit(b, pl)
		}
	}
	visit(doc, Place{})
}

func Known(src Source, id ids.AssetID) bool {
	if id.IsZero() {
		return true
	}
	if _, ok := asset.LookupBuiltin(id); ok {
		return true
	}
	if _, ok := src.PathOf(id); ok {
		return true
	}
	if _, buried := src.Grave(id); buried {
		return false
	}
	_, ok := src.Entry(id)
	return ok
}

type Missing struct {
	ID      ids.AssetID
	Grave   pipeline.Grave
	Buried  bool
	Refs    []Ref
	Suggest ids.AssetID
	Path    string
}

func (m Missing) Label() string {
	if m.Buried && m.Grave.Path != "" {
		return m.Grave.Path
	}
	return m.ID.String()
}

func MissingAssets(p *project.Project, src Source) []Missing {
	by := map[ids.AssetID]*Missing{}
	var order []ids.AssetID
	add := func(id ids.AssetID, r Ref) {
		m := by[id]
		if m == nil {
			m = &Missing{ID: id}
			by[id] = m
			order = append(order, id)
		}
		m.Refs = append(m.Refs, r)
	}
	if p != nil {
		for _, id := range p.StartupScenes {
			if by[id] == nil && !Known(src, id) {
				add(id, Ref{Project: true, Path: project.FileName})
			}
		}
	}
	assets := src.Assets()
	for _, a := range assets {
		e, ok := src.Entry(a.ID)
		if !ok {
			continue
		}
		for _, d := range e.Deps {
			if !Known(src, d) {
				add(d, Ref{Asset: a.ID, Path: a.Path, Kind: a.Kind})
			}
		}
	}
	out := make([]Missing, 0, len(order))
	for _, id := range order {
		m := by[id]
		if g, ok := src.Grave(id); ok {
			m.Grave, m.Buried = g, true
			base := strings.ToLower(path.Base(g.Path))
			for _, a := range assets {
				if a.Kind == g.Kind && strings.ToLower(path.Base(a.Path)) == base {
					m.Suggest, m.Path = a.ID, a.Path
					break
				}
			}
		}
		out = append(out, *m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label() < out[j].Label() })
	return out
}

type MissingNode struct {
	Scene  string
	Node   ids.NodeID
	Path   string
	Owner  string
	Field  string
	Target ids.NodeID
}

func FileMissingNodes(src Source, rel string) []MissingNode {
	data, err := src.SourceBytes(rel)
	if err != nil {
		return nil
	}
	doc, err := parseSource(data, rel)
	if err != nil {
		return nil
	}
	return MissingNodesIn(doc, rel)
}

func MissingNodes(src Source) []MissingNode {
	var out []MissingNode
	for _, a := range src.Assets() {
		if a.Kind == asset.ArtScene || a.Kind == asset.ArtPrefab {
			out = append(out, FileMissingNodes(src, a.Path)...)
		}
	}
	return out
}

func MissingNodesIn(doc *aetext.Node, scene string) []MissingNode {
	defined := map[string]bool{}
	var collect func(n *aetext.Node)
	collect = func(n *aetext.Node) {
		if n.Head == "node" {
			defined[n.Label] = true
		}
		for _, b := range n.Blocks {
			collect(b)
		}
	}
	collect(doc)
	var refs []string
	var scan func(v aetext.Value)
	scan = func(v aetext.Value) {
		switch v.Kind {
		case vNode:
			refs = append(refs, v.Str)
		case aetext.VList:
			for _, it := range v.List {
				scan(it)
			}
		case aetext.VStruct:
			for _, f := range v.Obj {
				scan(f.Value)
			}
		}
	}
	var walk func(n *aetext.Node)
	walk = func(n *aetext.Node) {
		for _, f := range n.Fields {
			scan(f.Value)
		}
		for _, f := range n.Attrs {
			scan(f.Value)
		}
		for _, b := range n.Blocks {
			walk(b)
		}
	}
	walk(doc)
	var out []MissingNode
	seen := map[string]bool{}
	for _, id := range refs {
		if id == "" || defined[id] || seen[id] {
			continue
		}
		nid, err := ids.ParseNodeID(id)
		if err != nil || nid.IsZero() {
			continue
		}
		seen[id] = true
		for _, pl := range textPlaces(doc, vNode, id) {
			out = append(out, MissingNode{Scene: scene, Node: pl.Node, Path: pl.Path, Owner: pl.Owner, Field: pl.Field, Target: nid})
		}
	}
	return out
}

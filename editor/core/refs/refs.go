package refs

import (
	"slices"
	"time"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/editor/core/prefabs"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/project/refactor"
	prefs "go.akarpov.ru/aego/project/refs"
	"go.akarpov.ru/aego/scene/prefab"
	"go.akarpov.ru/aego/scene/scriptcomp"
)

const RecoveryDir = refactor.RecoveryDir

type (
	Ref     = prefs.Ref
	Place   = prefs.Place
	Missing = prefs.Missing
)

type Hit struct {
	prefs.Hit
	Pending bool
	Scripts []ScriptLink
	Open    bool
	Dirty   bool
}

type MissingNode struct {
	prefs.MissingNode
	Open bool
}

type PrefabInfo interface {
	Info(d *document.SceneDocument, node ids.NodeID) (*prefabs.Info, bool)
}

type ScriptLink = prefs.ScriptLink

type ScriptIndex interface {
	ScriptRevision() (uint64, bool)
	PrefabLinks() []ScriptLink
}

type Service struct {
	Scripts ScriptIndex
	view    graphView
	Files   *assetops.Ops
	ctx     *context.Editor
	Prefabs PrefabInfo
	Now     func() time.Time
}

func New(ctx *context.Editor) *Service {
	return &Service{ctx: ctx, Now: time.Now, Files: &assetops.Ops{}}
}

func (s *Service) source() prefs.Source {
	if s.ctx.Pipeline == nil {
		return nil
	}
	return s.ctx.Pipeline
}

func leafAny(v schema.Value, leaf func(schema.Value) bool) bool {
	switch v.Kind {
	case schema.KindAssetRef, schema.KindNodeRef:
		return leaf(v)
	case schema.KindList:
		for _, it := range v.List {
			if leafAny(it, leaf) {
				return true
			}
		}
	case schema.KindStruct:
		if v.Obj != nil {
			for _, f := range v.Obj.Fields {
				if leafAny(f, leaf) {
					return true
				}
			}
		}
	}
	return false
}

func rewrite(v schema.Value, leaf func(schema.Value) (schema.Value, bool)) (schema.Value, bool) {
	switch v.Kind {
	case schema.KindAssetRef, schema.KindNodeRef:
		return leaf(v)
	case schema.KindList:
		var out []schema.Value
		for i, it := range v.List {
			nv, ok := rewrite(it, leaf)
			if !ok {
				continue
			}
			if out == nil {
				out = slices.Clone(v.List)
			}
			out[i] = nv
		}
		if out != nil {
			v.List = out
			return v, true
		}
	case schema.KindStruct:
		if v.Obj == nil {
			return v, false
		}
		var obj *schema.Object
		for i, f := range v.Obj.Fields {
			nv, ok := rewrite(f, leaf)
			if !ok {
				continue
			}
			if obj == nil {
				obj = &schema.Object{Type: v.Obj.Type, Fields: slices.Clone(v.Obj.Fields)}
			}
			obj.Fields[i] = nv
		}
		if obj != nil {
			v.Obj = obj
			return v, true
		}
	}
	return v, false
}

func isAsset(id ids.AssetID) func(schema.Value) bool {
	return func(v schema.Value) bool { return v.Kind == schema.KindAssetRef && v.Asset == id }
}

func swapAsset(from, to ids.AssetID) func(schema.Value) (schema.Value, bool) {
	return func(v schema.Value) (schema.Value, bool) {
		if v.Kind == schema.KindAssetRef && v.Asset == from {
			return schema.Asset(to), true
		}
		return v, false
	}
}

type visitFn func(id ids.NodeID, td *schema.TypeDescriptor, fd *schema.FieldDescriptor, owner string, v schema.Value)

func (s *Service) walk(d *document.SceneDocument, leaf func(schema.Value) bool, overrides bool, fn visitFn) {
	sc := d.Scene()
	reg := sc.Registry()
	root := sc.Root()
	unknown, hasUnknown := reg.ByName("engine.Unknown")
	for _, h := range sc.PreOrder() {
		if h == root || !sc.IsAlive(h) {
			continue
		}
		id := sc.ID(h)
		var info *prefabs.Info
		if overrides && s.Prefabs != nil {
			if inf, ok := s.Prefabs.Info(d, id); ok && !inf.Missing {
				info = inf
			}
		}
		visit := func(td *schema.TypeDescriptor, owner string) {
			for i := range td.Fields {
				fd := &td.Fields[i]
				v, err := d.Props.Get(id, td.ID, fd.ID)
				if err != nil || !leafAny(v, leaf) {
					continue
				}
				if info != nil && !info.Added(id) && !info.Overridden(id, owner, fd.Name) {
					continue
				}
				fn(id, td, fd, owner, v)
			}
		}
		sc.ComponentsOf(h, func(t schema.TypeID) {
			if (hasUnknown && t == unknown.ID) || t == scriptcomp.ScriptTypeID {
				return
			}
			if td, ok := reg.ByID(t); ok {
				visit(td, td.FullName)
			}
		})
		if scs, ok := scriptcomp.ScriptsOf(sc, h); ok {
			for i := range scs.Attachments {
				name := scs.Attachments[i].TypeName
				if td, ok := reg.ByName(name); ok && td.Kind == schema.TypeScript {
					visit(td, prefab.ScriptOwner(name))
				}
			}
		}
	}
}

func (s *Service) livePlaces(d *document.SceneDocument, leaf func(schema.Value) bool) []Place {
	var out []Place
	sc := d.Scene()
	s.walk(d, leaf, false, func(id ids.NodeID, td *schema.TypeDescriptor, fd *schema.FieldDescriptor, _ string, _ schema.Value) {
		out = append(out, Place{Node: id, Path: sc.Path(sc.Handle(id)), Owner: td.FullName, Field: fd.Name})
	})
	return out
}

func apply(h *history.History, label string, fn func(*history.Transaction) error) error {
	tx := h.Begin(label)
	if err := fn(tx); err != nil {
		tx.Abort()
		return err
	}
	tx.Commit()
	return nil
}

func (s *Service) MissingAssets() []Missing {
	src := s.source()
	if src == nil {
		return nil
	}
	s.Refresh()
	return prefs.MissingAssets(s.ctx.Project, overlay{src, s.view.graph})
}

func (s *Service) MissingNodes() []MissingNode {
	pl := s.ctx.Pipeline
	if pl == nil {
		return nil
	}
	var out []MissingNode
	for _, a := range pl.Assets() {
		if a.Kind != asset.ArtScene && a.Kind != asset.ArtPrefab {
			continue
		}
		if d := s.ctx.Docs.Find(a.Path); d != nil {
			out = append(out, s.liveMissingNodes(d)...)
			continue
		}
		for _, m := range prefs.FileMissingNodes(pl, a.Path) {
			out = append(out, MissingNode{MissingNode: m})
		}
	}
	return out
}

func (s *Service) liveMissingNodes(d *document.SceneDocument) []MissingNode {
	sc := d.Scene()
	dead := func(v schema.Value) bool {
		if v.Kind != schema.KindNodeRef || v.Node.IsZero() {
			return false
		}
		h := sc.Handle(v.Node)
		return h.IsZero() || !sc.IsAlive(h)
	}
	var out []MissingNode
	s.walk(d, dead, false, func(id ids.NodeID, td *schema.TypeDescriptor, fd *schema.FieldDescriptor, _ string, v schema.Value) {
		var target ids.NodeID
		leafAny(v, func(x schema.Value) bool {
			if dead(x) {
				target = x.Node
				return true
			}
			return false
		})
		m := prefs.MissingNode{Scene: d.Path, Node: id, Path: sc.Path(sc.Handle(id)), Owner: td.FullName, Field: fd.Name, Target: target}
		out = append(out, MissingNode{MissingNode: m, Open: true})
	})
	return out
}

func (s *Service) ClearNode(m MissingNode) error {
	d, err := s.ctx.Docs.Open(m.Scene)
	if err != nil {
		return err
	}
	is := func(v schema.Value) bool { return v.Kind == schema.KindNodeRef && v.Node == m.Target }
	type edit struct {
		node ids.NodeID
		t    schema.TypeID
		f    schema.FieldID
		v    schema.Value
	}
	var edits []edit
	s.walk(d, is, true, func(id ids.NodeID, td *schema.TypeDescriptor, fd *schema.FieldDescriptor, _ string, v schema.Value) {
		if fd.Flags.Has(schema.FlagReadOnly) {
			return
		}
		nv, ok := rewrite(v, func(x schema.Value) (schema.Value, bool) {
			if is(x) {
				return schema.Node(ids.NodeID{}), true
			}
			return x, false
		})
		if ok {
			edits = append(edits, edit{node: id, t: td.ID, f: fd.ID, v: nv})
		}
	})
	if len(edits) == 0 {
		return nil
	}
	return apply(d.History, i18n.Tr("editor.history.clear_missing_node_reference", "Clear Missing Node Reference"), func(tx *history.Transaction) error {
		for _, e := range edits {
			if err := d.Props.Set(tx, []ids.NodeID{e.node}, e.t, e.f, e.v); err != nil {
				return err
			}
		}
		return nil
	})
}

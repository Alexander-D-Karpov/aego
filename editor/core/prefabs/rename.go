package prefabs

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/prefab"
	"go.akarpov.ru/aego/scene/sceneio"
)

// A name edit can update existing nodes in place without changing any handles.
type prefabRename struct {
	svc              *Service
	label            string
	doc              *document.SceneDocument
	source, selected ids.NodeID
	file             fileChange
	key              prefab.Key
	before, after    string
	// A sibling can already have a local override equal to the newly applied name.
	keep map[instanceNode]bool
}

type instanceNode struct {
	doc  document.ID
	node ids.NodeID
}

func (s *Service) renameCommand(label string, f fileChange, src *source) (*prefabRename, bool) {
	reg := s.ctx.Types.Schema()
	old, err := sceneio.ParsePrefab(f.before, f.rel, reg)
	if err != nil {
		return nil, false
	}
	next, err := sceneio.ParsePrefab(f.after, f.rel, reg)
	if err != nil {
		return nil, false
	}
	c := &prefabRename{svc: s, label: label, doc: s.ctx.Docs.Get(src.doc), source: src.node, selected: src.selected, file: f}
	// Confirm the complete model diff consists of one authored name.
	byKey, _ := prefab.Index(next)
	old.Walk(func(n, _ *prefab.Node) {
		if c.key != "" || n.Instance != nil {
			return
		}
		m := byKey[n.Key]
		if m == nil || m.Instance != nil || m.Name() == n.Name() {
			return
		}
		c.key, c.before, c.after = n.Key, n.Name(), m.Name()
		n.Comp(prefab.OwnerNode).Set(prefab.FieldName, schema.String(c.after))
	})
	if c.doc == nil || c.key == "" || !bytes.Equal(sceneio.EncodePrefab(reg, old), sceneio.EncodePrefab(reg, next)) {
		return nil, false
	}
	return c, true
}

func (c *prefabRename) Label() string              { return c.label }
func (c *prefabRename) Merge(history.Command) bool { return false }
func (c *prefabRename) Do(history.Target) error {
	return fmt.Errorf("prefab rename requires standalone publication")
}
func (c *prefabRename) Undo(history.Target) error {
	return fmt.Errorf("prefab rename requires standalone publication")
}
func (c *prefabRename) PrepareUndo(t history.Target) (func() (bool, error), error) {
	return c.prepare(t, false)
}
func (c *prefabRename) PrepareRedo(t history.Target) (func() (bool, error), error) {
	return c.prepare(t, true)
}

func (c *prefabRename) prepare(target history.Target, forward bool) (func() (bool, error), error) {
	old, next := c.before, c.after
	if !forward {
		old, next = next, old
	}
	return c.svc.prepareFileEdit(target, c.doc, c.file, forward, nil, func(lib, dest *sceneio.Library) (*fileSceneEdit, error) {
		byDocument := make(map[*document.SceneDocument][]scene.NodeHandle)
		keep := c.keep
		if keep == nil {
			keep = make(map[instanceNode]bool)
		}
		// Compare expanded baselines so inherited placements follow the rename, while overrides authored by intermediate prefabs keep their own name.
		keysByPrefab := make(map[ids.AssetID]map[prefab.Key]bool)
		var sourceNodes []scene.NodeHandle
		for _, t := range c.svc.affected(lib, map[ids.AssetID]bool{c.file.id: true}, false) {
			sc := t.doc.Scene()
			pi, _ := sceneio.InstanceOf(sc, sc.Handle(t.node))
			keys, known := keysByPrefab[pi.Prefab]
			if !known {
				var err error
				keys, err = changedNameKeys(pi.Prefab, lib, dest, old, next)
				if err != nil {
					return nil, err
				}
				keysByPrefab[pi.Prefab] = keys
			}
			for id, key := range pi.Keys {
				if !keys[key] {
					continue
				}
				h := sc.Handle(id)
				if !sc.IsAlive(h) {
					continue
				}
				name := sc.Name(h)
				if t.doc == c.doc && t.node == c.source && (id == c.selected || c.keep == nil && c.selected == c.source && name == c.after) {
					sourceNodes = append(sourceNodes, h)
					continue
				}
				if c.keep == nil && name != old {
					keep[instanceNode{t.doc.ID, id}] = true
				}
				if name == old && !keep[instanceNode{t.doc.ID, id}] {
					byDocument[t.doc] = append(byDocument[t.doc], h)
				}
			}
		}
		sc := c.doc.Scene()
		if len(sourceNodes) != 1 || sc.Name(sourceNodes[0]) != c.after {
			return nil, fmt.Errorf("cannot identify a single source node for the prefab rename")
		}
		var edits []func() func()
		for _, doc := range c.svc.ctx.Docs.Docs() {
			nodes := byDocument[doc]
			if len(nodes) == 0 {
				continue
			}
			slices.SortFunc(nodes, func(a, b scene.NodeHandle) int { return cmp.Compare(a.Index, b.Index) })
			apply, ok := doc.Scene().PrepareRenames(nodes, next)
			if !ok {
				return nil, fmt.Errorf("prefab rename conflicts with a sibling name in %s", doc.Path)
			}
			edits = append(edits, apply)
		}
		return &fileSceneEdit{publish: func() func() {
			c.keep = keep
			c.selected = sc.ID(sourceNodes[0])
			return publishDocumentEdits(edits)
		}}, nil
	})
}

func changedNameKeys(owner ids.AssetID, from, to *sceneio.Library, old, next string) (map[prefab.Key]bool, error) {
	expand := func(lib *sceneio.Library) (*prefab.Node, error) {
		m, ok := lib.Prefab(owner)
		if !ok {
			return nil, fmt.Errorf("missing prefab %s", owner)
		}
		root, _, err := prefab.Expand(lib, m, nil)
		return root, err
	}
	a, err := expand(from)
	if err != nil {
		return nil, err
	}
	b, err := expand(to)
	if err != nil {
		return nil, err
	}
	nodes, _ := prefab.Index(b)
	keys := map[prefab.Key]bool{}
	a.Walk(func(n, _ *prefab.Node) {
		if dst := nodes[n.Key]; dst != nil && n.Name() == old && dst.Name() == next {
			keys[n.Key] = true
		}
	})
	return keys, nil
}

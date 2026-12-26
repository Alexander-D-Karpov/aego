package sceneio

import (
	"bytes"
	"strings"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/prefab"
)

func wrapDoc(b *aetext.Node) []byte {
	doc := &aetext.Node{Head: "prefab"}
	doc.Attrs = append(doc.Attrs, aetext.Field{Name: "version", Value: aetext.Int(FormatVersion)})
	if b != nil {
		doc.Blocks = append(doc.Blocks, b)
	}
	return aetext.Write(doc)
}

func EncodePrefab(reg *schema.Registry, root *prefab.Node) []byte {
	w := &writer{reg: reg}
	return wrapDoc(w.modelNode(root, localID, nil))
}

func EncodeInstance(reg *schema.Registry, label ids.NodeID, inst *prefab.Instance) []byte {
	w := &writer{reg: reg}
	return wrapDoc(w.instanceBlock(label, inst))
}

func SaveSubtreeWith(s *scene.Scene, root scene.NodeHandle, lib *Library) []byte {
	return save(s, root, "prefab", true, lib)
}

func SaveFlat(s *scene.Scene, root scene.NodeHandle, deep bool) []byte {
	w := &writer{reg: s.Registry(), lib: NewLibrary(s.Registry(), s.Resolver()), flatten: root, plain: deep}
	return wrapDoc(w.node(s, root))
}

func OwnerRoot(s *scene.Scene, h scene.NodeHandle) (scene.NodeHandle, *PrefabInstance, bool) {
	for c := h; !c.IsZero() && c != s.Root() && s.IsAlive(c); c = s.Parent(c) {
		if pi, ok := InstanceOf(s, c); ok && (pi.Owner || pi.Missing) {
			return c, pi, true
		}
	}
	return scene.NodeHandle{}, nil, false
}

func Overrides(s *scene.Scene, h scene.NodeHandle, lib *Library) (*prefab.Instance, error) {
	pi, ok := InstanceOf(s, h)
	if !ok || !pi.Owner {
		return nil, errs.New(errs.SceneNoComponent, "node is not a prefab instance", log.F("node", s.Name(h)))
	}
	if lib == nil {
		lib = NewLibrary(s.Registry(), s.Resolver())
	}
	inst, ok := (&writer{reg: s.Registry(), lib: lib}).computeInstance(s, h, pi)
	if !ok {
		return nil, errs.New(errs.SceneIOParse, "cannot compute the prefab overrides", log.F("prefab", pi.Prefab.String()))
	}
	return inst, nil
}

// NearestPrefabRoot returns the closest enclosing nested, owner or missing prefab root.
func NearestPrefabRoot(s *scene.Scene, h scene.NodeHandle) (scene.NodeHandle, *PrefabInstance, bool) {
	for c := h; !c.IsZero() && c != s.Root() && s.IsAlive(c); c = s.Parent(c) {
		if pi, ok := InstanceOf(s, c); ok && (pi.Owner || pi.Nested || pi.Missing) {
			return c, pi, true
		}
	}
	return scene.NodeHandle{}, nil, false
}

// UnpackVariantToBase encodes an instance relative to its base, or as a flat tree.
func UnpackVariantToBase(s *scene.Scene, root scene.NodeHandle, basePrefab ids.AssetID, lib *Library) ([]byte, error) {
	pi, ok := InstanceOf(s, root)
	if !ok || !pi.Owner {
		return nil, errs.New(errs.SceneNoComponent, "node is not a prefab instance")
	}
	if basePrefab.IsZero() {
		return SaveFlat(s, root, false), nil
	}
	if lib == nil {
		lib = NewLibrary(s.Registry(), s.Resolver())
	}
	variant, ok := lib.Prefab(pi.Prefab)
	if !ok || variant.Instance == nil || variant.Instance.Prefab != basePrefab {
		return nil, errs.New(errs.SceneIOParse, "the requested prefab is not the variant's direct base")
	}
	base, ok := lib.Prefab(basePrefab)
	if !ok || len(pi.Extra) != 0 || !pi.Orphans.Empty() || variant.Instance.Raw != nil || !variant.Instance.Overrides.Orphans().Empty() {
		return nil, errs.New(errs.SceneIOParse, "cannot safely rebase prefab with missing or unresolved data")
	}
	baseTree, _, err := prefab.Expand(lib, base, nil)
	if err != nil {
		return nil, err
	}
	_, orphans, err := prefab.Expand(lib, base, &variant.Instance.Overrides)
	if err != nil || !orphans.Empty() {
		return nil, errs.New(errs.SceneIOParse, "cannot safely rebase unresolved variant overrides")
	}
	baseNodes, _ := prefab.Index(baseTree)
	for _, n := range baseNodes {
		if n.Missing {
			return nil, errs.New(errs.SceneIOParse, "cannot safely rebase a prefab with missing nested instances")
		}
	}
	oldRoot := prefab.LocalKey(variant.Local)
	if pi.Keys[s.ID(root)] != oldRoot {
		return nil, errs.New(errs.SceneIOParse, "variant instance root identity does not match its source")
	}
	rebased := *pi
	rebased.Prefab = basePrefab
	rebased.Keys = make(map[ids.NodeID]prefab.Key, len(pi.Keys))
	used := make(map[prefab.Key]bool, len(pi.Keys))
	for id, key := range pi.Keys {
		var next prefab.Key
		if key == oldRoot {
			next = baseTree.Key
		} else if rest, found := strings.CutPrefix(string(key), string(oldRoot)+"/"); found {
			next = prefab.Key(rest)
			if baseNodes[next] == nil {
				next = prefab.LocalKey(id)
				if baseNodes[next] != nil {
					return nil, errs.New(errs.SceneIOParse, "variant node identity collides with the base prefab")
				}
			}
		} else {
			return nil, errs.New(errs.SceneIOParse, "variant node identity is outside the variant root")
		}
		if used[next] {
			return nil, errs.New(errs.SceneIOParse, "variant node identities collide after rebasing")
		}
		used[next] = true
		rebased.Keys[id] = next
	}
	inst, ok := (&writer{reg: s.Registry(), lib: lib}).computeInstance(s, root, &rebased)
	if !ok {
		return nil, errs.New(errs.SceneIOParse, "cannot compute variant overrides against base prefab")
	}
	encoded := EncodeInstance(s.Registry(), s.ID(root), inst)
	check, report, err := Load(encoded, "rebased prefab", s.Types(), s.Resolver(), LoadOptions{KeepIDs: true, Prefabs: lib})
	if err != nil || len(report.Missing) != 0 || len(report.Unresolved) != 0 {
		return nil, errs.New(errs.SceneIOParse, "cannot verify the rebased prefab instance")
	}
	checkRoot := check.Handle(s.ID(root))
	if checkRoot.IsZero() || !bytes.Equal(SaveFlat(s, root, false), SaveFlat(check, checkRoot, false)) {
		return nil, errs.New(errs.SceneIOParse, "rebased prefab does not preserve the instance")
	}
	return encoded, nil
}

package stdlib

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
	"go.akarpov.ru/aego/script/bind"
)

func installPrefabNode(n *bind.Module) {
	bind.Func1(n, "IsPrefabInstance", func(c *bind.Ctx, h scene.NodeHandle) bool {
		s, ok := alive(c, h)
		if !ok {
			return false
		}
		_, in := sceneio.PrefabRoot(s, h)
		return in
	}, bind.Doc("IsPrefabInstance reports whether the node is a prefab copy or lies inside one."),
		bind.Example("if node.IsPrefabInstance() {"))
	bind.Func1(n, "PrefabRoot", func(c *bind.Ctx, h scene.NodeHandle) scene.NodeHandle {
		s, ok := alive(c, h)
		if !ok {
			return scene.NodeHandle{}
		}
		r, _ := sceneio.PrefabRoot(s, h)
		return r
	}, bind.Doc("PrefabRoot returns the root of the nearest prefab copy that holds the node, the node itself for a root, or nil."),
		bind.Example("owner := node.PrefabRoot()\nowner.Destroy()"))
}

func prefabOr(c *bind.Ctx, name, folder, fallback string) asset.Ref[asset.Prefab] {
	var zero asset.Ref[asset.Prefab]
	s, ok := sceneOf(c)
	if !ok {
		return zero
	}
	src, ok := s.Resolver().(asset.PrefabSource)
	if !ok || !ids.PrefabDirectory(folder) || !ids.PrefabPath(fallback) {
		c.Fail("PrefabOr needs a project folder, a fallback .aeprefab path and a mounted asset index")
		return zero
	}
	base, ok := src.PrefabID(fallback)
	if !ok {
		c.Failf("required fallback prefab %q is missing or ambiguous", fallback)
		return zero
	}
	if ids.PrefabPath(name) && len(folder)+1+len(name) <= 512 {
		if id, found := src.PrefabID(folder + "/" + name); found {
			return asset.NewRef[asset.Prefab](id)
		}
	}
	return asset.NewRef[asset.Prefab](base)
}

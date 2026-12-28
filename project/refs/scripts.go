package refs

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

type ScriptLink struct {
	File, Target string
	Line, Offset int
	Folder       bool
}

func (l ScriptLink) key() string {
	if l.Folder {
		return l.Target + "/"
	}
	return l.Target
}

func (l ScriptLink) Place() Place {
	return Place{Owner: "scene.PrefabOr", Field: fmt.Sprintf("%s · %d", l.key(), l.Line)}
}

// ScriptLinks indexes one checked source revision. Asset paths change independently.
type ScriptLinks struct {
	links, sources map[string][]ScriptLink
	prefabs        []Ref
}

func (v *ScriptLinks) Reset(links []ScriptLink) {
	v.links, v.sources = nil, nil
	if len(links) == 0 {
		return
	}
	v.links = map[string][]ScriptLink{}
	v.sources = map[string][]ScriptLink{}
	for _, link := range links {
		key := link.key()
		v.links[key] = append(v.links[key], link)
		v.sources[link.File] = append(v.sources[link.File], link)
	}
}

func (v *ScriptLinks) InvalidatePaths() { v.prefabs = nil }

func (v *ScriptLinks) Uses(name string) map[string][]ScriptLink {
	if len(v.links) == 0 {
		return nil
	}
	uses := map[string][]ScriptLink{}
	add := func(key string) {
		for _, link := range v.links[key] {
			uses[link.File] = append(uses[link.File], link)
		}
	}
	add(name)
	for i, c := range name {
		if c == '/' {
			add(name[:i+1])
		}
	}
	for _, list := range uses {
		slices.SortFunc(list, func(a, b ScriptLink) int { return a.Offset - b.Offset })
	}
	return uses
}

// Only a dynamic first argument makes the whole directory a possible dependency.
func (v *ScriptLinks) Targets(graph *asset.Dependencies, file string) map[ids.AssetID][]ScriptLink {
	links := v.sources[file]
	if len(links) == 0 {
		return nil
	}
	if v.prefabs == nil {
		v.prefabs = []Ref{}
		graph.EachSource(asset.ArtPrefab, func(id ids.AssetID, name string) {
			v.prefabs = append(v.prefabs, Ref{Asset: id, Path: name, Kind: asset.ArtPrefab})
		})
		slices.SortFunc(v.prefabs, func(a, b Ref) int { return strings.Compare(a.Path, b.Path) })
	}
	found := map[ids.AssetID][]ScriptLink{}
	for _, link := range links {
		key := link.key()
		i, exact := slices.BinarySearchFunc(v.prefabs, key, func(r Ref, path string) int {
			return strings.Compare(r.Path, path)
		})
		if link.Folder {
			for ; i < len(v.prefabs) && strings.HasPrefix(v.prefabs[i].Path, key); i++ {
				id := v.prefabs[i].Asset
				found[id] = append(found[id], link)
			}
		} else if exact {
			id := v.prefabs[i].Asset
			found[id] = append(found[id], link)
		}
	}
	for _, list := range found {
		slices.SortFunc(list, func(a, b ScriptLink) int { return a.Offset - b.Offset })
	}
	return found
}

package bundle

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
)

type BundleKind string

const (
	BundleCore   BundleKind = "core"
	BundleShared BundleKind = "shared"
	BundleLevel  BundleKind = "level"
)

type InclusionReason struct {
	AssetID    ids.AssetID `json:"assetId"`
	Name       string      `json:"name"`
	Kind       string      `json:"kind"`
	Bundle     string      `json:"bundle"`
	SizeBytes  int64       `json:"sizeBytes"`
	IncludedBy []string    `json:"includedBy"`
}

type LogicalBundle struct {
	Name   string        `json:"name"`
	Kind   BundleKind    `json:"kind"`
	Assets []ids.AssetID `json:"assets"`
	Bytes  int64         `json:"bytes"`
}

type Plan struct {
	Bundles []LogicalBundle   `json:"bundles"`
	Reasons []InclusionReason `json:"reasons"`
}

// BuildPlan partitions assets into core, per-level and shared bundles for lazy or streamed scenes.
func BuildPlan(idx *asset.Index, startScene ids.AssetID, lazyLevels []ids.AssetID) *Plan {
	if idx == nil {
		return &Plan{}
	}
	levelRoots := map[ids.AssetID]bool{}
	for _, id := range lazyLevels {
		if id != startScene && !id.IsZero() {
			levelRoots[id] = true
		}
	}
	reach := map[ids.AssetID]map[string]bool{}
	mark := func(id ids.AssetID, owner string) {
		if reach[id] == nil {
			reach[id] = map[string]bool{}
		}
		reach[id][owner] = true
	}

	var walk func(id ids.AssetID, owner string, visited map[ids.AssetID]bool)
	walk = func(id ids.AssetID, owner string, visited map[ids.AssetID]bool) {
		if id.IsZero() || visited[id] {
			return
		}
		visited[id] = true
		e, ok := idx.Lookup(id)
		if !ok || e.Missing {
			return
		}
		mark(id, owner)
		for _, dep := range e.Deps {
			// Each lazy destination is traversed from its own root.
			if levelRoots[dep] {
				continue
			}
			walk(dep, owner, visited)
		}
	}

	// 1. Core roots: scripts, shaders, and startScene
	coreVisited := map[ids.AssetID]bool{}
	idx.Each(func(e *asset.Entry) {
		if e.Missing {
			return
		}
		if e.Kind == asset.ArtScript || e.Kind == asset.ArtShader {
			walk(e.ID, "core", coreVisited)
		}
	})
	if !startScene.IsZero() {
		walk(startScene, "core", coreVisited)
	}

	// 2. Per-level roots
	for lvl := range levelRoots {
		walk(lvl, "level:"+lvl.String(), map[ids.AssetID]bool{})
	}

	byBundle := map[string]*LogicalBundle{
		"core":   {Name: "core", Kind: BundleCore},
		"shared": {Name: "shared", Kind: BundleShared},
	}
	for lvl := range levelRoots {
		name := "level:" + lvl.String()
		byBundle[name] = &LogicalBundle{Name: name, Kind: BundleLevel}
	}

	var reasons []InclusionReason
	idx.Each(func(e *asset.Entry) {
		ownersMap := reach[e.ID]
		if len(ownersMap) == 0 {
			return
		}
		var owners []string
		for k := range ownersMap {
			owners = append(owners, k)
		}
		slices.Sort(owners)

		var target string
		switch {
		case ownersMap["core"]:
			target = "core"
		case len(owners) > 1:
			target = "shared"
		default:
			target = owners[0]
		}
		var sz int64
		for _, a := range e.Artifacts {
			sz += a.Size
		}
		b := byBundle[target]
		b.Assets = append(b.Assets, e.ID)
		b.Bytes += sz
		reasons = append(reasons, InclusionReason{
			AssetID:    e.ID,
			Name:       e.Name,
			Kind:       string(e.Kind),
			Bundle:     target,
			SizeBytes:  sz,
			IncludedBy: owners,
		})
	})

	var bundles []LogicalBundle
	for _, b := range byBundle {
		if len(b.Assets) > 0 {
			bundles = append(bundles, *b)
		}
	}
	slices.SortFunc(bundles, func(a, b LogicalBundle) int { return strings.Compare(a.Name, b.Name) })
	return &Plan{Bundles: bundles, Reasons: reasons}
}

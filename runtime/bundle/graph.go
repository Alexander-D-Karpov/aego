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
	Source     string        `json:"source,omitempty"`
	Parents    []ids.AssetID `json:"parents,omitempty"`
	Root       string        `json:"root,omitempty"`
	AssetID    ids.AssetID   `json:"assetId"`
	Name       string        `json:"name"`
	Kind       string        `json:"kind"`
	Bundle     string        `json:"bundle"`
	SizeBytes  int64         `json:"sizeBytes"`
	IncludedBy []string      `json:"includedBy"`
}

type LogicalBundle struct {
	Name   string        `json:"name"`
	Kind   BundleKind    `json:"kind"`
	Assets []ids.AssetID `json:"assets"`
	Bytes  int64         `json:"bytes"`
}

type MissingInput struct {
	AssetID ids.AssetID   `json:"assetId"`
	Parents []ids.AssetID `json:"parents,omitempty"`
}

type Plan struct {
	Missing   []MissingInput    `json:"missing,omitempty"`
	Unreached []ids.AssetID     `json:"unreached,omitempty"`
	Bundles   []LogicalBundle   `json:"bundles"`
	Reasons   []InclusionReason `json:"reasons"`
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

	g := asset.NewDependencies(idx)
	missing := map[ids.AssetID]bool{}
	roots := map[ids.AssetID]string{}
	walk := func(queue []ids.AssetID, owner string) {
		visited := map[ids.AssetID]bool{}
		for i := 0; i < len(queue); i++ {
			id := queue[i]
			if id.IsZero() || visited[id] {
				continue
			}
			visited[id] = true
			e, ok := idx.Lookup(id)
			if !ok || e.Missing || e.Error != "" {
				if _, builtin := asset.LookupBuiltin(id); !builtin {
					missing[id] = true
				}
				continue
			}
			mark(id, owner)
			for _, dep := range e.Deps {
				if !levelRoots[dep] && !visited[dep] {
					queue = append(queue, dep)
				}
			}
		}
	}
	core := []ids.AssetID{startScene}
	roots[startScene] = "startup"
	idx.Each(func(e *asset.Entry) {
		switch e.Kind {
		case asset.ArtScript, asset.ArtShader, asset.ArtLocales:
			if !e.Missing {
				core = append(core, e.ID)
				roots[e.ID] = string(e.Kind)
			}
		}
	})
	walk(core, "core")
	for lvl := range levelRoots {
		roots[lvl] = "scene"
		walk([]ids.AssetID{lvl}, "level:"+lvl.String())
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
	var unreached []ids.AssetID
	idx.Each(func(e *asset.Entry) {
		ownersMap := reach[e.ID]
		if len(ownersMap) == 0 {
			if !e.Missing && e.Error == "" {
				unreached = append(unreached, e.ID)
			}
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
			AssetID: e.ID, Source: e.Source, Root: roots[e.ID], Parents: g.Users(e.ID),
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
			slices.SortFunc(b.Assets, asset.CompareID)
			bundles = append(bundles, *b)
		}
	}
	slices.SortFunc(bundles, func(a, b LogicalBundle) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(reasons, func(a, b InclusionReason) int { return asset.CompareID(a.AssetID, b.AssetID) })
	slices.SortFunc(unreached, asset.CompareID)
	out := &Plan{Bundles: bundles, Reasons: reasons, Unreached: unreached}
	for id := range missing {
		out.Missing = append(out.Missing, MissingInput{AssetID: id, Parents: g.Users(id)})
	}
	slices.SortFunc(out.Missing, func(a, b MissingInput) int { return asset.CompareID(a.AssetID, b.AssetID) })
	return out
}

// ProjectPlan gives every additional scene a load boundary while retaining the full compatibility inventory.
func ProjectPlan(idx *asset.Index, start ids.AssetID) *Plan {
	var lazy []ids.AssetID
	if idx != nil {
		idx.Each(func(e *asset.Entry) {
			if e.Kind == asset.ArtScene && e.ID != start && !e.Missing {
				lazy = append(lazy, e.ID)
			}
		})
	}
	return BuildPlan(idx, start, lazy)
}

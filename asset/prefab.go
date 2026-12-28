package asset

import "go.akarpov.ru/aego/core/ids"

type PrefabSource interface {
	PrefabID(name string) (ids.AssetID, bool)
}

// PrefabPaths leaves ambiguous names unresolved regardless of insertion order.
func PrefabPaths(idx *Index) map[string]ids.AssetID {
	paths := make(map[string]ids.AssetID)
	if idx == nil {
		return paths
	}
	idx.Each(func(e *Entry) {
		if e.Kind != ArtPrefab || e.Missing || e.Error != "" || !ids.PrefabPath(e.Source) {
			return
		}
		if _, ok := e.Artifact(ArtPrefab); !ok {
			return
		}
		if _, ok := paths[e.Source]; ok {
			paths[e.Source] = ids.AssetID{}
			return
		}
		paths[e.Source] = e.ID
	})
	return paths
}

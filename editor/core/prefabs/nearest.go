package prefabs

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/project/refactor"
	"go.akarpov.ru/aego/scene/prefab"
	"go.akarpov.ru/aego/scene/sceneio"
)

func NearestForTest(lib *sceneio.Library, id ids.AssetID, key prefab.Key) (ids.AssetID, bool) {
	return refactor.Nearest(lib, id, key)
}

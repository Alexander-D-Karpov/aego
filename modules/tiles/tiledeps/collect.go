// Package tiledeps reads scene dependencies without the native tile renderer.
package tiledeps

import (
	"fmt"

	"go.akarpov.ru/aego/asset/tilechunks"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

const NameTilemap = "tiles.Tilemap2D"

// CollectTilemapDependencies follows occupied palette entries without loading runtime components.
func CollectTilemapDependencies(n *aetext.Node, out map[ids.AssetID]bool) error {
	if n.Head != "component" || n.Label != NameTilemap {
		return nil
	}
	v, ok := n.Field("chunkData")
	if !ok {
		return nil
	}
	if v.Kind != aetext.VString {
		return fmt.Errorf("Tilemap2D.chunkData must be a string")
	}
	return tilechunks.Walk(v.Str, func(c tilechunks.View) {
		for i := range c.CellCount() {
			_, p, _ := c.Cell(i)
			id, _, _ := c.Ref(int(p) - 1)
			out[id] = true
		}
	})
}

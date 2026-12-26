// Package authoring prepares tile document mutations used by the editor and automation.
package authoring

import (
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene/mutate"
)

func importOps(node, chunks string, edits []tiles.LayerPropertyChange) []mutate.Op {
	ops := []mutate.Op{mutate.TilemapChunkSet(node, tiles.NameTilemap+".chunkData", chunks)}
	for _, edit := range edits {
		ops = append(ops, mutate.SetValue(node, tiles.NameTilemap+"."+edit.Field, edit.Value))
	}
	return ops
}

func TiledLayerOps(node string, plan tiles.TiledLayerImport) []mutate.Op {
	return append(importOps(node, plan.Chunks, plan.Diff.PropertyEdits), mutate.SetValue(node, tiles.NameTilemap+".tiledImportData", aetext.String(plan.Baseline)))
}
func LDtkLayerOps(node string, plan tiles.LDtkLayerImport) []mutate.Op {
	return append(importOps(node, plan.Chunks, plan.Visual.PropertyEdits), mutate.SetValue(node, tiles.NameTilemap+".intGridData", aetext.String(plan.IntGrid)), mutate.SetValue(node, tiles.NameTilemap+".ldtkImportData", aetext.String(plan.Baseline)))
}

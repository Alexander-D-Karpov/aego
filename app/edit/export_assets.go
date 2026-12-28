package edit

import (
	"slices"

	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/services"
)

// Follow the packaged graph. A newer editor revision can already have different paths.
func assetRows(layout *export.Composition) []services.ExportAsset {
	shared := make(map[string]bool)
	for _, b := range layout.Blocks {
		if len(b.Owners) > 1 {
			for _, owner := range b.Owners {
				shared[owner] = true
			}
		}
	}
	byID := make(map[string]int, len(layout.Assets))
	rows := make([]services.ExportAsset, len(layout.Assets))
	var queue []int
	for i, item := range layout.Assets {
		id, err := ids.ParseAssetID(item.ID)
		if err != nil {
			continue
		}
		byID[item.ID] = i
		rows[i] = services.ExportAsset{ID: id, Path: item.Source, Bundle: item.Bundle, Size: item.Prepared, Stored: item.Stored, Charged: item.Charged, Startup: item.Startup, Shared: shared[item.ID], Root: item.Root}
		if item.Root != "" {
			queue = append(queue, i)
		}
	}
	// Roots and dependencies are sorted by asset ID in the export inventory.
	for n := 0; n < len(queue); n++ {
		i := queue[n]
		for _, dep := range layout.Assets[i].Dependencies {
			j, ok := byID[dep]
			if !ok || i == j {
				continue
			}
			if rows[j].Root != "" || !rows[j].Parent.IsZero() {
				if rows[j].Parent != rows[i].ID {
					rows[j].OtherParents++
				}
				continue
			}
			rows[j].Parent = rows[i].ID
			queue = append(queue, j)
		}
	}
	rows = slices.DeleteFunc(rows, func(row services.ExportAsset) bool { return row.ID.IsZero() })
	slices.SortFunc(rows, func(a, b services.ExportAsset) int {
		if a.Stored > b.Stored {
			return -1
		}
		if a.Stored < b.Stored {
			return 1
		}
		return asset.CompareID(a.ID, b.ID)
	})
	return rows
}

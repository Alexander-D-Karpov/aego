package edit

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/services"
	exportpanel "go.akarpov.ru/aego/editor/panels/export"
)

func TestReportInclusion(t *testing.T) {
	id := func(n uint64) ids.AssetID { return ids.AssetID{Lo: n} }
	key := func(n uint64) string { return id(n).String() }
	layout := &export.Composition{
		Assets: []export.AssetRecord{
			{ID: key(1), Source: "start.aescene", Root: "startup", Dependencies: []string{key(2), key(4)}},
			{ID: key(2), Source: "long.aeprefab", Dependencies: []string{key(3)}},
			{ID: key(3), Source: "other.aeprefab", Dependencies: []string{key(4)}},
			{ID: key(4), Source: "first.png", Bundle: "core", Stored: 42, Charged: 42, Startup: 42, Dependencies: []string{key(2)}},
			{ID: key(5), Source: "second.png", Bundle: "shared", Stored: 42},
		},
		Blocks: []export.Block{{Owners: []string{key(4), key(5)}, Physical: 42, Startup: true}},
	}
	rows := assetRows(layout)
	a, b := rows[0], rows[1]
	if len(rows) != 5 || a.ID != id(4) || a.Parent != id(1) || a.OtherParents != 1 || !a.Shared || !b.Shared || a.Startup != 42 || b.Startup != 0 || a.Charged+b.Charged != 42 || a.Stored != b.Stored {
		t.Fatalf("wrong asset ownership or graph %+v", rows)
	}
	panel := exportpanel.New(exportpanel.Deps{})
	panel.ShowReport("web", exportpanel.Release, services.ExportReport{Out: "game", Assets: rows}, "")
	if hint := panel.AssetHint(a.ID); !strings.Contains(hint, "start.aescene → first.png") || strings.Contains(hint, "other.aeprefab") {
		t.Fatal(hint)
	}
}

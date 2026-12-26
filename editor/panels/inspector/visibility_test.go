package inspector

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/schema"
)

func TestInspectorScrollFollowsItsTarget(t *testing.T) {
	p := &Panel{}
	d := &document.SceneDocument{ID: 1, Path: "try.aescene"}
	node := ids.NewNodeID()
	asset := ids.NewAssetID()
	p.scrollTarget(d, []ids.NodeID{node}, ids.AssetID{})
	p.nodes = append(p.nodes, node)
	p.scroll, p.content = 144, 800
	p.scrollTarget(d, []ids.NodeID{node}, ids.AssetID{})
	if p.scroll != 144 || p.content != 800 {
		t.Fatal("same selection lost its scroll position")
	}
	reopened := &document.SceneDocument{ID: d.ID, Path: d.Path}
	p.scrollTarget(reopened, []ids.NodeID{node}, ids.AssetID{})
	if p.doc != reopened || p.scroll != 144 || p.content != 800 {
		t.Fatal("reset lost the viewport or retained the old document")
	}
	for _, next := range []*document.SceneDocument{
		{ID: 2, Path: d.Path},
		{ID: 2, Path: "another.aescene"},
	} {
		p.scroll, p.content = 144, 800
		p.scrollTarget(next, []ids.NodeID{node}, ids.AssetID{})
		if p.scroll != 0 || p.content != 0 {
			t.Fatal("another document inherited scroll for matching node IDs")
		}
	}
	p.scroll, p.content = 144, 800
	p.scrollTarget(nil, nil, asset)
	if p.scroll != 0 || p.content != 0 || len(p.nodes) != 0 {
		t.Fatal("audio clip inherited the previous node's scroll")
	}
	p.scroll, p.content = 200, 750
	p.scrollTarget(nil, nil, asset)
	if p.scroll != 200 || p.content != 750 {
		t.Fatal("same clip lost its scroll position")
	}
	p.scrollTarget(d, []ids.NodeID{node}, ids.AssetID{})
	if p.scroll != 0 || p.content != 0 {
		t.Fatal("first component popup inherited the clip's scroll")
	}
}

func TestSelectionFilterPreservesRemainingTypedRowsAndSchema(t *testing.T) {
	types, _ := testTypes(t)
	td, _ := types.Schema().ByName("test.Rows")
	before := plan(td, false)
	got := planFiltered(td, false, func(fd *schema.FieldDescriptor) bool {
		return fd.Name != "layer" && fd.Name != "flipY"
	})
	want := []fieldRow{{1, -1}, {2, -1}, {3, -1}, {5, -1}, {6, -1}, {7, -1}}
	if len(got) != len(want) {
		t.Fatalf("filtered rows: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d: %v, expected %v", i, got[i], want[i])
		}
	}
	after := plan(td, false)
	for i := range before {
		if before[i] != after[i] {
			t.Fatal("selection-specific visibility mutated shared schema")
		}
	}
}

package mutate

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/prefab"
	"go.akarpov.ru/aego/scene/sceneio"
)

func TestUnpackPromotesDirectNestedPrefab(t *testing.T) {
	types := scene.NewTypes(schema.NewRegistry())
	if err := sceneio.RegisterUnknown(types); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	lib := sceneio.NewLibrary(types.Schema(), nil)
	innerID, outerID := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}
	innerRoot := ids.NodeID{Lo: 1}
	innerChild := ids.NodeID{Lo: 2}
	outerRoot := ids.NodeID{Lo: 3}
	innerSlot := ids.NodeID{Lo: 4}
	instanceID := ids.NodeID{Lo: 5}

	inner := prefab.NewNode(innerRoot, "Inner", false)
	inner.Children = []*prefab.Node{prefab.NewNode(innerChild, "Child", false)}
	outer := prefab.NewNode(outerRoot, "Outer", false)
	outer.Children = []*prefab.Node{{Local: innerSlot, Instance: &prefab.Instance{Prefab: innerID}}}
	lib.Set(innerID, inner)
	lib.Set(outerID, outer)
	src := sceneio.EncodeInstance(types.Schema(), instanceID, &prefab.Instance{Prefab: outerID})
	d, err := Load(src, "test.aeprefab", Env{Types: types, Library: lib})
	if err != nil {
		t.Fatal(err)
	}
	s := d.Scene
	root := s.Handle(instanceID)
	nested := s.Child(root, "Inner")
	child := s.Child(nested, "Child")
	if nested.IsZero() || child.IsZero() {
		t.Fatal("nested prefab did not load")
	}
	nestedID, childID := s.ID(nested), s.ID(child)
	outerInstance, _ := sceneio.InstanceOf(s, root)
	if got := outerInstance.Keys[nestedID]; got != prefab.LocalKey(innerSlot) {
		t.Fatalf("nested root key = %q, want %q", got, prefab.LocalKey(innerSlot))
	}
	s.SetName(child, "Edited child")
	result, err := d.Apply(Tx{Ops: []Op{Unpack("#"+instanceID.String(), false)}})
	if err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		pi, ok := sceneio.InstanceOf(s, s.Handle(nestedID))
		if !ok || !pi.Owner || pi.Nested || pi.Prefab != innerID {
			t.Fatalf("nested prefab not promoted: %+v", pi)
		}
		if pi.Keys[nestedID] != prefab.LocalKey(innerRoot) || pi.Keys[childID] != prefab.LocalKey(innerChild) {
			t.Fatalf("promoted keys = %v", pi.Keys)
		}
		if s.Name(s.Handle(childID)) != "Edited child" {
			t.Fatal("nested override was lost")
		}
		back, _, err := sceneio.Load(d.Bytes(), "saved.aeprefab", types, nil, sceneio.LoadOptions{KeepIDs: true, Prefabs: lib})
		if err != nil {
			t.Fatal(err)
		}
		if pi, ok := sceneio.InstanceOf(back, back.Handle(nestedID)); !ok || !pi.Owner || pi.Prefab != innerID {
			t.Fatalf("saved nested prefab lost its link: %+v", pi)
		}
		if back.Name(back.Handle(childID)) != "Edited child" {
			t.Fatal("saved nested override was lost")
		}
	}
	check()
	if _, err := d.Apply(result.Inverse); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Apply(result.Redo); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestUnpackKeepsDeeperPrefabNested(t *testing.T) {
	types := scene.NewTypes(schema.NewRegistry())
	if err := sceneio.RegisterUnknown(types); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	lib := sceneio.NewLibrary(types.Schema(), nil)
	leafID, middleID, outerID := ids.AssetID{Lo: 11}, ids.AssetID{Lo: 12}, ids.AssetID{Lo: 13}
	leaf := prefab.NewNode(ids.NodeID{Lo: 11}, "Leaf", false)
	leaf.Children = []*prefab.Node{prefab.NewNode(ids.NodeID{Lo: 12}, "Detail", false)}
	middle := prefab.NewNode(ids.NodeID{Lo: 13}, "Middle", false)
	middle.Children = []*prefab.Node{{Local: ids.NodeID{Lo: 14}, Instance: &prefab.Instance{Prefab: leafID}}}
	outer := prefab.NewNode(ids.NodeID{Lo: 15}, "Outer", false)
	outer.Children = []*prefab.Node{{Local: ids.NodeID{Lo: 16}, Instance: &prefab.Instance{Prefab: middleID}}}
	lib.Set(leafID, leaf)
	lib.Set(middleID, middle)
	lib.Set(outerID, outer)
	instanceID := ids.NodeID{Lo: 17}
	d, err := Load(sceneio.EncodeInstance(types.Schema(), instanceID, &prefab.Instance{Prefab: outerID}), "nested.aeprefab", Env{Types: types, Library: lib})
	if err != nil {
		t.Fatal(err)
	}
	s := d.Scene
	root := s.Handle(instanceID)
	middleNode := s.Child(root, "Middle")
	leafNode := s.Child(middleNode, "Leaf")
	detail := s.Child(leafNode, "Detail")
	if middleNode.IsZero() || leafNode.IsZero() || detail.IsZero() {
		t.Fatal("nested prefab tree did not load")
	}
	middleNodeID, leafNodeID, detailID := s.ID(middleNode), s.ID(leafNode), s.ID(detail)
	s.SetName(detail, "Edited detail")
	result, err := d.Apply(Tx{Ops: []Op{Unpack("#"+instanceID.String(), false)}})
	if err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		m, ok := sceneio.InstanceOf(s, s.Handle(middleNodeID))
		if !ok || !m.Owner || m.Nested || m.Prefab != middleID {
			t.Fatalf("direct nested prefab was not promoted: %+v", m)
		}
		inner, ok := sceneio.InstanceOf(s, s.Handle(leafNodeID))
		if !ok || inner.Owner || !inner.Nested || inner.Prefab != leafID {
			t.Fatalf("deeper prefab was not kept nested: %+v", inner)
		}
		back, report, err := sceneio.Load(d.Bytes(), "saved.aeprefab", types, nil, sceneio.LoadOptions{KeepIDs: true, Prefabs: lib})
		if err != nil || len(report.Missing) != 0 || back.Name(back.Handle(detailID)) != "Edited detail" {
			t.Fatalf("nested prefab round trip lost data: %v %+v", err, report)
		}
		inner, ok = sceneio.InstanceOf(back, back.Handle(leafNodeID))
		if !ok || inner.Owner || !inner.Nested || inner.Prefab != leafID {
			t.Fatalf("round trip lost nested prefab ownership: %+v", inner)
		}
	}
	check()
	if _, err := d.Apply(result.Inverse); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Apply(result.Redo); err != nil {
		t.Fatal(err)
	}
	check()
}

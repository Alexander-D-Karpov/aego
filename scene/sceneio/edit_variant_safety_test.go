package sceneio

import (
	"bytes"
	"maps"
	"reflect"
	"testing"

	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/prefab"
)

const rebaseVariantID = "f0000000000000000000000000000003"

const rebaseVariant = `prefab version=1 {
  node "c0000000000000000000000000000003" prefab=asset("f0000000000000000000000000000001") {
    override "a0000000000000000000000000000001" prop="test.Health.max" value=9 {}
  }
}`

const rebaseScene = `scene version=1 {
  node "d0000000000000000000000000000001" prefab=asset("f0000000000000000000000000000003") {}
}`

func TestRebaseVariantKeepsAddedNodesAndLiveState(t *testing.T) {
	f := newFixture(t, map[string]string{enemyPrefab: enemySrc, rebaseVariantID: rebaseVariant})
	s, _ := f.load(rebaseScene)
	root := s.Handle(nodeID(t, squadRoot))
	added := s.Create(root, "Local child")
	s.Flush()
	addedID := s.ID(added)
	health, ok := scene.Get[pfHealth](s, root)
	if !ok {
		t.Fatal("health component missing")
	}
	health.Target = scene.NewNodeRef(addedID)
	pi, _ := InstanceOf(s, root)
	oldPrefab, oldKeys := pi.Prefab, maps.Clone(pi.Keys)
	before := SaveFlat(s, root, false)
	encoded, err := UnpackVariantToBase(s, root, assetID(t, enemyPrefab), f.lib)
	if err != nil {
		t.Fatal(err)
	}
	if pi.Prefab != oldPrefab || !reflect.DeepEqual(pi.Keys, oldKeys) || !bytes.Equal(SaveFlat(s, root, false), before) {
		t.Fatal("rebasing changed the live instance")
	}
	back, report := f.load(string(encoded))
	if len(report.Missing) != 0 || !back.IsAlive(back.Handle(addedID)) {
		t.Fatal("rebasing lost the added node")
	}
	backHealth, ok := scene.Get[pfHealth](back, back.Handle(nodeID(t, squadRoot)))
	if !ok || backHealth.Target.NodeRefID() != addedID {
		t.Fatal("rebasing lost the reference to the added node")
	}
}

func TestRebaseVariantRejectsUnrelatedBaseAndOrphans(t *testing.T) {
	const unrelated = "f0000000000000000000000000000004"
	for _, test := range []string{"unrelated", "orphan"} {
		t.Run(test, func(t *testing.T) {
			f := newFixture(t, map[string]string{enemyPrefab: enemySrc, rebaseVariantID: rebaseVariant, unrelated: enemySrc})
			s, _ := f.load(rebaseScene)
			root := s.Handle(nodeID(t, squadRoot))
			pi, _ := InstanceOf(s, root)
			target := assetID(t, unrelated)
			if test == "orphan" {
				target = assetID(t, enemyPrefab)
				pi.Orphans.Props = append(pi.Orphans.Props, prefab.PropOverride{Node: prefab.LocalKey(nodeID(t, enemyRoot)), Prop: prefab.PropKey{Owner: "test.Health", Field: "max"}, Value: schema.Float32(7), Orphan: true})
			}
			oldPrefab, oldKeys, oldOrphans := pi.Prefab, maps.Clone(pi.Keys), pi.Orphans.Clone()
			before := SaveFlat(s, root, false)
			if _, err := UnpackVariantToBase(s, root, target, f.lib); err == nil {
				t.Fatal("unsafe rebase was accepted")
			}
			if pi.Prefab != oldPrefab || !reflect.DeepEqual(pi.Keys, oldKeys) || !reflect.DeepEqual(pi.Orphans, oldOrphans) || !bytes.Equal(SaveFlat(s, root, false), before) {
				t.Fatal("rejected rebase changed the live instance")
			}
		})
	}
}

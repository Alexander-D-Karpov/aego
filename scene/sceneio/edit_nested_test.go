package sceneio

import (
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/scene"
)

func TestNearestPrefabRoot(t *testing.T) {
	f := newFixture(t, map[string]string{enemyPrefab: enemySrc, squadPrefab: squadSrc})
	s, _ := f.load(squadSceneSrc)
	root := s.Handle(nodeID(t, squadRoot))
	enemy := s.Child(root, "Enemy")
	stomp := s.Child(enemy, "Stomp")
	got, pi, ok := NearestPrefabRoot(s, stomp)
	if !ok || got != enemy || !pi.Nested {
		t.Fatalf("nearest = %v, prefab = %+v", got, pi)
	}
	got, pi, ok = NearestPrefabRoot(s, root)
	if !ok || got != root || !pi.Owner {
		t.Fatalf("owner = %v, prefab = %+v", got, pi)
	}
	if _, _, ok := NearestPrefabRoot(s, s.Root()); ok {
		t.Fatal("scene root is not an instance")
	}
}

func TestUnpackVariantToBaseFlatAndMissing(t *testing.T) {
	f := newFixture(t, map[string]string{enemyPrefab: enemySrc})
	s, _ := f.load(instanceSrc)
	root := s.Handle(nodeID(t, sceneRoot))
	pi, _ := InstanceOf(s, root)
	before := pi.Prefab
	if _, err := UnpackVariantToBase(s, root, ids.AssetID{Lo: 99}, f.lib); err == nil || pi.Prefab != before {
		t.Fatal("missing base must fail without changing the original prefab")
	}
	flat, err := UnpackVariantToBase(s, root, ids.AssetID{}, f.lib)
	if err != nil {
		t.Fatal(err)
	}
	back, _ := f.load(string(flat))
	backRoot := back.Handle(nodeID(t, sceneRoot))
	if _, ok := InstanceOf(back, backRoot); ok {
		t.Fatal("flat output retained the prefab instance")
	}
	health, ok := scene.Get[pfHealth](back, backRoot)
	if !ok || health.Max != 7 {
		t.Fatalf("flat output lost the override: %+v", health)
	}
}

func TestUnpackVariantToBasePreservesOverrides(t *testing.T) {
	const variantID = "f0000000000000000000000000000003"
	const variantSrc = `prefab version=1 {
  node "c0000000000000000000000000000003" prefab=asset("f0000000000000000000000000000001") {
    override "a0000000000000000000000000000001" prop="test.Health.max" value=9 {}
  }
}`
	const variantScene = `scene version=1 {
  node "d0000000000000000000000000000001" prefab=asset("f0000000000000000000000000000003") {}
}`
	f := newFixture(t, map[string]string{enemyPrefab: enemySrc, variantID: variantSrc})
	s, rep := f.load(variantScene)
	if len(rep.Missing) != 0 {
		t.Fatalf("variant did not load: %+v", rep.Missing)
	}
	root := s.Handle(nodeID(t, squadRoot))
	health, ok := scene.Get[pfHealth](s, root)
	if !ok || health.Max != 9 {
		t.Fatalf("variant override = %+v", health)
	}
	health.Max = 11
	stomp := s.Child(root, "Stomp")
	stompID := s.ID(stomp)
	s.SetName(stomp, "Edited stomp")
	pi, _ := InstanceOf(s, root)
	before := pi.Prefab
	data, err := UnpackVariantToBase(s, root, assetID(t, enemyPrefab), f.lib)
	if err != nil {
		t.Fatal(err)
	}
	if pi.Prefab != before {
		t.Fatal("conversion changed the original prefab identity")
	}
	back, rep := f.load(string(data))
	if len(rep.Missing) != 0 {
		t.Fatalf("base instance did not load: %+v", rep.Missing)
	}
	backRoot := back.Handle(nodeID(t, squadRoot))
	backPI, ok := InstanceOf(back, backRoot)
	if !ok || !backPI.Owner || backPI.Prefab != assetID(t, enemyPrefab) {
		t.Fatalf("base instance = %+v", backPI)
	}
	gotHealth, ok := scene.Get[pfHealth](back, backRoot)
	if !ok || gotHealth.Max != 11 || back.Name(back.Handle(stompID)) != "Edited stomp" {
		t.Fatalf("overrides lost: health=%+v, child=%q", gotHealth, back.Name(back.Handle(stompID)))
	}
	if target, ok := gotHealth.Target.Resolve(back); !ok || back.ID(target) != stompID {
		t.Fatal("internal node reference was not preserved")
	}
}

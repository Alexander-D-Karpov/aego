package sceneio

import (
	"bytes"
	"reflect"
	"testing"

	"go.akarpov.ru/aego/format/aetext"
)

func encodeAESCText(t *testing.T, text string) []byte {
	t.Helper()
	doc, err := aetext.Parse([]byte(text), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	return EncodeAESC(doc)
}

func TestAESCSceneLoadAndOutlineMatchText(t *testing.T) {
	const source = `scene version=1 {
  node "10000000000000000000000000000001" name="Parent" enabled=true layers=1 {
    transform { position=[2, 3] rotation=0 scale=[1, 1] }
    node "10000000000000000000000000000002" name="Child" enabled=false layers=1 {}
  }
}`
	binary := encodeAESCText(t, source)
	if !IsAESC(binary) {
		t.Fatal("encoded scene is not recognized as AESC")
	}
	types := newRegistry(t)
	textScene, _, err := Load([]byte(source), "scene.aescene", types, nil, opts())
	if err != nil {
		t.Fatal(err)
	}
	binaryScene, _, err := Load(binary, "scene.aescene", types, nil, opts())
	if err != nil {
		t.Fatal(err)
	}
	if text, compiled := Save(textScene), Save(binaryScene); !bytes.Equal(text, compiled) {
		t.Fatalf("scene differs after decoding:\n%s\n---\n%s", text, compiled)
	}
	textOutline, err := Outline([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	binaryOutline, err := Outline(binary)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(textOutline, binaryOutline) {
		t.Fatalf("outlines differ: text=%+v binary=%+v", textOutline, binaryOutline)
	}
}

func TestAESCPrefabNestedInstance(t *testing.T) {
	f := newFixture(t, nil)
	for id, source := range map[string]string{enemyPrefab: enemySrc, squadPrefab: squadSrc} {
		p, err := ParsePrefab(encodeAESCText(t, source), id, f.types.Schema())
		if err != nil {
			t.Fatal(err)
		}
		f.lib.Set(assetID(t, id), p)
	}
	s, report, err := Load(encodeAESCText(t, squadSceneSrc), "fixture", f.types, nil, LoadOptions{KeepIDs: true, Prefabs: f.lib})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Warnings) != 0 || len(report.Missing) != 0 || len(report.Unresolved) != 0 {
		t.Fatalf("unexpected load report: %+v", report)
	}
	root := s.Handle(nodeID(t, squadRoot))
	enemy := s.Child(root, "Enemy")
	stomp := s.Child(enemy, "Stomp")
	if enemy.IsZero() || stomp.IsZero() || s.Local(enemy).Position.X != 2 {
		t.Fatal("nested prefab or its override was lost")
	}
	f.stable(s)
}

func TestAESCDocumentValidationAndMigration(t *testing.T) {
	for _, text := range []string{`wrong version=1 {}`, `scene version=999 {}`} {
		for _, src := range [][]byte{[]byte(text), encodeAESCText(t, text)} {
			if _, err := parseDocument(src, "fixture", &Report{}); err == nil {
				t.Fatalf("invalid document was accepted: %s", text)
			}
		}
	}
	const old = `scene version=0 {
  node "10000000000000000000000000000001" name="Old" {
    transform { pos=[2, 3] }
  }
}`
	for _, src := range [][]byte{[]byte(old), encodeAESCText(t, old)} {
		report := &Report{}
		doc, err := parseDocument(src, "fixture", report)
		if err != nil {
			t.Fatal(err)
		}
		transform := doc.Block("node", "").Block("transform", "")
		if _, ok := transform.Field("position"); !ok || len(report.Warnings) == 0 {
			t.Fatal("old document was not migrated and reported")
		}
	}
}

func TestAESCCorruptDataIsRejected(t *testing.T) {
	data := encodeAESCText(t, `scene version=1 {}`)
	data[len(data)-1] ^= 1
	if _, err := parseDocument(data, "fixture", &Report{}); err == nil {
		t.Fatal("scene loader accepted a bad checksum")
	}
	if _, err := Outline(data); err == nil {
		t.Fatal("outline accepted a bad checksum")
	}
}

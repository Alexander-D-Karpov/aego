package integration

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/editor/core/prefabs"
	"go.akarpov.ru/aego/format/aetext"
)

func TestSavePrefabPublishesMatchingAESC(t *testing.T) {
	_, ctx := openEditor(t)
	const rel = "prefabs/aesc-save.aeprefab"
	if err := ctx.NewPrefab(rel); err != nil {
		t.Fatal(err)
	}
	doc := ctx.Doc()
	if doc == nil || doc.Path != rel {
		t.Fatal("new prefab was not opened")
	}
	s := doc.Scene()
	root := s.FirstChild(s.Root())
	if root.IsZero() {
		t.Fatal("new prefab has no root")
	}
	if err := doc.Props.Rename(nil, s.ID(root), "Saved prefab"); err != nil {
		t.Fatal(err)
	}
	if err := prefabs.New(ctx).SaveDocument(doc); err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(ctx.Pipeline.Abs(rel))
	if err != nil || !bytes.Contains(source, []byte(`name="Saved prefab"`)) {
		t.Fatalf("saved source is missing the change: %v", err)
	}
	id, ok := ctx.Pipeline.Lookup(rel)
	if !ok {
		t.Fatal("saved prefab is missing from the asset index")
	}
	artifact, ok := ctx.Loader.Prefab(id)
	if !ok || !aetext.IsAESC(artifact) {
		t.Fatal("saved prefab did not publish an AESC artifact")
	}
	decoded, err := aetext.DecodeAESC(artifact, rel)
	if err != nil || !bytes.Equal(aetext.Write(decoded), source) {
		t.Fatalf("AESC artifact does not match the saved source: %v", err)
	}
	if doc.Dirty() {
		t.Fatal("successfully saved prefab remained dirty")
	}
}

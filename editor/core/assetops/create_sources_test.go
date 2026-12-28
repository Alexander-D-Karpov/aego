package assetops

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
)

func pairSources(t *testing.T, ctx *context.Editor, second []byte) []pipeline.SourceEdit {
	t.Helper()
	var edits []pipeline.SourceEdit
	for _, item := range []struct {
		path string
		body []byte
	}{{"assets/image.aeshader", []byte("image")}, {"assets/effect.aemat", second}} {
		meta, err := ctx.Pipeline.NewSourceMeta(item.path)
		if err != nil {
			t.Fatal(err)
		}
		edits = append(edits, pipeline.SourceEdit{Path: item.path, After: item.body}, pipeline.SourceEdit{Path: item.path + pipeline.MetaSuffix, After: pipeline.WriteMeta(meta)})
	}
	return edits
}

func TestCreateSourcesAtomicPairHistoryAndDirtyBinaryGuard(t *testing.T) {
	ctx := sourceContext(t)
	edits := pairSources(t, ctx, []byte("effect"))
	var ops Ops
	created, err := ops.CreateSources(ctx, edits)
	if err != nil || len(created) != 2 {
		t.Fatalf("creation: %v, %v", created, err)
	}
	original := map[string][]byte{}
	for _, edit := range edits {
		body, err := ctx.Pipeline.SourceBytes(edit.Path)
		if err != nil || body == nil {
			t.Fatalf("missing pair member %s: %v", edit.Path, err)
		}
		original[edit.Path] = body
	}
	// Keep caller-owned buffers out of retained history.
	edits[0].After[0] = 'X'
	doc, err := ctx.Docs.AcquireAsset(document.AssetRequest{Asset: created[0], Path: "assets/image.aeshader", Kind: asset.ArtShaderInclude})
	if err != nil {
		t.Fatal(err)
	}
	dirty := true
	doc.Binding.Dirty = func() bool { return dirty }
	if err := ops.Undo(ctx); err == nil || !ops.CanUndo() || ops.CanRedo() {
		t.Fatal("creation undo accepted dirty structured pixels or lost its entry")
	}
	for path, want := range original {
		got, _ := ctx.Pipeline.SourceBytes(path)
		if !bytes.Equal(got, want) {
			t.Fatalf("dirty guard partially deleted %s", path)
		}
	}
	dirty = false
	// A recovery awaiting an explicit user decision is not represented by Dirty(), but removing its source would still destroy a valid recovery path.
	doc.Binding.PendingRecovery = func() bool { return true }
	if err := ops.Undo(ctx); err == nil || !ops.CanUndo() || ops.CanRedo() {
		t.Fatal("creation undo accepted an unresolved recovery")
	}
	for path, want := range original {
		got, err := ctx.Pipeline.SourceBytes(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("pending recovery guard changed %s: %v", path, err)
		}
	}
	doc.Binding.PendingRecovery = nil
	if err := ops.Undo(ctx); err != nil {
		t.Fatal(err)
	}
	if ops.CanUndo() || !ops.CanRedo() || ctx.Docs.AssetDocument(created[0]) != nil {
		t.Fatal("pair did not have one complete undo including its clean view")
	}
	for path := range original {
		if got, err := ctx.Pipeline.SourceBytes(path); err != nil || got != nil {
			t.Fatalf("undo left %s: %v", path, err)
		}
	}
	if err := ops.Redo(ctx); err != nil {
		t.Fatal(err)
	}
	for path, want := range original {
		got, _ := ctx.Pipeline.SourceBytes(path)
		if !bytes.Equal(got, want) {
			t.Fatalf("redo changed source or metadata %s", path)
		}
	}
	for i, path := range []string{"assets/image.aeshader", "assets/effect.aemat"} {
		if id, ok := ctx.Pipeline.Lookup(path); !ok || id != created[i] {
			t.Fatal("redo changed a stable asset identity")
		}
	}
}

func TestCreateSourcesConflictPreflightAndImportRollback(t *testing.T) {
	t.Run("import failure", func(t *testing.T) {
		ctx := sourceContext(t)
		edits := pairSources(t, ctx, []byte("reject"))
		var ops Ops
		if _, err := ops.CreateSources(ctx, edits); err == nil {
			t.Fatal("invalid second source was accepted")
		}
		for _, edit := range edits {
			if got, err := ctx.Pipeline.SourceBytes(edit.Path); err != nil || got != nil {
				t.Fatalf("failed batch left %s: %v", edit.Path, err)
			}
		}
		if ops.CanUndo() || ops.CanRedo() {
			t.Fatal("rolled-back creation produced a history entry")
		}
	})
	t.Run("external change guards whole group", func(t *testing.T) {
		ctx := sourceContext(t)
		edits := pairSources(t, ctx, []byte("effect"))
		var ops Ops
		if _, err := ops.CreateSources(ctx, edits); err != nil {
			t.Fatal(err)
		}
		const external = "externally edited"
		if err := os.WriteFile(ctx.Pipeline.Abs(edits[2].Path), []byte(external), 0644); err != nil {
			t.Fatal(err)
		}
		if err := ops.Undo(ctx); err == nil {
			t.Fatal("undo overwrote an external writer")
		}
		if !Exists(ctx, edits[0].Path) || !Exists(ctx, edits[1].Path) || !ops.CanUndo() {
			t.Fatal("external conflict partially applied the group")
		}
		got, _ := ctx.Pipeline.SourceBytes(edits[2].Path)
		if string(got) != external {
			t.Fatal("external source changed")
		}
	})
	t.Run("existing sidecar blocks all creation", func(t *testing.T) {
		ctx := sourceContext(t)
		edits := pairSources(t, ctx, []byte("effect"))
		if err := os.WriteFile(ctx.Pipeline.Abs(edits[3].Path), edits[3].After, 0644); err != nil {
			t.Fatal(err)
		}
		var ops Ops
		if _, err := ops.CreateSources(ctx, edits); err == nil || Exists(ctx, edits[0].Path) || Exists(ctx, edits[2].Path) || ops.CanUndo() {
			t.Fatal("existing metadata was not rejected before writes")
		}
	})
}

func TestDeleteRechecksWorkingDocumentAndRecovery(t *testing.T) {
	ctx := sourceContext(t)
	var setup, history Ops
	files := pairSources(t, ctx, []byte("effect"))
	list, err := setup.CreateSources(ctx, files)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanDelete(ctx, list)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ctx.Docs.AcquireAsset(document.AssetRequest{Asset: list[0], Path: files[0].Path, Kind: asset.ArtShaderInclude})
	if err != nil {
		t.Fatal(err)
	}
	for _, pending := range []bool{true, false} {
		doc.Binding.Dirty = func() bool { return !pending }
		doc.Binding.PendingRecovery = func() bool { return pending }
		if err := history.Delete(ctx, plan); err == nil || history.CanUndo() {
			t.Fatal("accepted a pending or dirty document", pending)
		}
		if _, err := PlanDelete(ctx, list); err == nil {
			t.Fatal("preview accepted pending document", pending)
		}
		for _, e := range files {
			if data, err := ctx.Pipeline.SourceBytes(e.Path); err != nil || len(data) == 0 {
				t.Fatal(e.Path, err)
			}
		}
	}
	doc.Binding.Dirty = nil
	doc.Binding.PendingRecovery = nil
	if err := history.Delete(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if ctx.Docs.AssetDocument(list[0]) != nil {
		t.Fatal("orphaned clean document")
	}
	if err := history.Undo(ctx); err != nil {
		t.Fatal(err)
	}
	if history.CanUndo() || !history.CanRedo() {
		t.Fatal("asset deletion was split across history")
	}
	for i, id := range list {
		if restored, ok := ctx.Pipeline.Lookup(files[2*i].Path); !ok || restored != id {
			t.Fatal(i, restored, id)
		}
	}
}

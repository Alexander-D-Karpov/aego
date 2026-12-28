package integration

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/refs"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
)

func TestAssetDelete(t *testing.T) {
	defer i18n.Default().SetLanguage(i18n.Default().Language())
	assetVariants(t, checkAssetDelete)
}

func checkAssetDelete(t *testing.T, name string, current, extension, live bool) {
	s := assetCodeSession(t, current, extension, live)
	ctx, g := s.App.Context(), s.App.References()
	pl := ctx.Pipeline
	files := []string{"assets/relays.aedialogue", "assets/operator.aedialogue"}
	list := make([]ids.AssetID, len(files))
	original := map[string][]byte{}
	for i, path := range files {
		id, ok := pl.Lookup(path)
		if !ok {
			t.Fatal(path)
		}
		list[i] = id
		for _, file := range []string{path, path + ".meta"} {
			data, err := pl.SourceBytes(file)
			if err != nil || len(data) == 0 {
				t.Fatal(file, err)
			}
			original[file] = data
		}
	}
	if live {
		owner, field, target := "signal.radio.Receiver", "Contact", list[0]
		if extension {
			owner, field, target = "archive.Relay", "backup", list[1]
		}
		td, ok := ctx.Scene().Registry().ByName(owner)
		if !ok {
			t.Fatal(owner)
		}
		fd, ok := td.Field(field)
		if !ok {
			t.Fatal(field)
		}
		node := ctx.Scene().ID(ctx.Scene().Find(ctx.Scene().Root(), "Receiver"))
		if err := ctx.Props().Set(nil, []ids.NodeID{node}, td.ID, fd.ID, schema.Asset(target)); err != nil || !ctx.Doc().Dirty() {
			t.Fatal("edit", err)
		}
	}
	check := func(exists bool) {
		t.Helper()
		for file, want := range original {
			got, err := pl.SourceBytes(file)
			if err != nil || exists && !bytes.Equal(got, want) || !exists && got != nil {
				t.Fatal("source mismatch", file, exists, err)
			}
		}
		for i, file := range files {
			if id, ok := pl.Lookup(file); ok != exists || ok && id != list[i] {
				t.Fatal("identity", file, exists, id)
			}
		}
		if ctx.Doc().Dirty() != live {
			t.Fatal("scene edits changed")
		}
	}
	plan := func() *refs.Deletion {
		t.Helper()
		p, err := g.PlanDelete(list)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Paths()) != len(original) || p.Bytes() == 0 || len(p.Users) == 0 || p.First.IsZero() {
			t.Fatalf("preview: %+v", p)
		}
		var repairs, backup bool
		for _, id := range list {
			for _, hit := range g.Find(id) {
				if hit.Ref.Path != "scenes/main.aescene" {
					continue
				}
				if hit.Err != nil || hit.Dirty != live {
					t.Fatal("scene hit", hit)
				}
				for _, place := range hit.Places {
					field := strings.ToLower(place.String())
					repairs = repairs || strings.Contains(field, "repairs")
					backup = backup || strings.Contains(field, "backup")
				}
			}
		}
		if !repairs || backup != extension {
			t.Fatalf("missing impact, repairs=%t backup=%t", repairs, backup)
		}
		return p
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(pl.Abs(path), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	locked := files[1]
	if extension {
		locked += ".meta"
	}
	job := plan()
	if live {
		if err := ctx.Undo(); err != nil {
			t.Fatal(err)
		}
		if err := job.Apply(); err == nil {
			t.Fatal("stale live scene")
		}
		if err := ctx.Redo(); err != nil {
			t.Fatal(err)
		}
		check(true)
		job = plan()
	}
	if err := os.Chmod(pl.Abs(locked), 0444); err != nil {
		t.Fatal(err)
	}
	if err := job.Apply(); err == nil || !strings.Contains(err.Error(), locked) {
		t.Fatal("read-only apply", err)
	}
	if _, err := g.PlanDelete(list); err == nil {
		t.Fatal("read-only preview")
	}
	check(true)
	if err := os.Chmod(pl.Abs(locked), 0644); err != nil {
		t.Fatal(err)
	}
	job = plan()
	changed := append(bytes.Clone(original[locked]), '\n')
	write(locked, changed)
	if err := job.Apply(); err == nil {
		t.Fatal("ignored external change")
	}
	if data, err := pl.SourceBytes(locked); err != nil || !bytes.Equal(data, changed) {
		t.Fatal("overwrote external change", err)
	}
	write(locked, original[locked])
	check(true)
	if g.Files.CanUndo() {
		t.Fatal("failed deletion entered history")
	}
	job = plan()
	if err := job.Apply(); err != nil {
		t.Fatal(err)
	}
	check(false)
	write(locked, changed)
	if err := g.Files.Undo(ctx); err == nil || !g.Files.CanUndo() {
		t.Fatal("ignored undo conflict", err)
	}
	if data, err := pl.SourceBytes(files[0]); err != nil || data != nil {
		t.Fatal("partial undo", err)
	}
	if data, err := pl.SourceBytes(locked); err != nil || !bytes.Equal(data, changed) {
		t.Fatal("overwrote replacement", err)
	}
	if err := os.Remove(pl.Abs(locked)); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := g.Files.Undo(ctx); err != nil {
			t.Fatal(err)
		}
		check(true)
		restored := plan()
		if restored.Revision() != job.Revision() {
			t.Fatal("source or sidecar changed after undo")
		}
		if i == 0 {
			if err := g.Files.Redo(ctx); err != nil {
				t.Fatal(err)
			}
			check(false)
		}
	}
	t.Logf("deletion %s/conflict checked", name)
	t.Logf("deletion %s/read-only checked", name)
}

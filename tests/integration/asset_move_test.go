package integration

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/tests/storyreplay"
)

func TestAssetRelocation(t *testing.T) {
	defer i18n.Default().SetLanguage(i18n.Default().Language())
	assetVariants(t, checkAssetRelocation)
}

func checkAssetRelocation(t *testing.T, name string, current, extension, live bool) {
	s := assetCodeSession(t, current, extension, live)
	ctx, g := s.App.Context(), s.App.References()
	pl := ctx.Pipeline
	const original = storyreplay.RelayPath
	const moved = "assets/archive/relays.aedialogue"
	const renamed = "assets/archive/power.aedialogue"
	from, ok := pl.Lookup(original)
	if !ok {
		t.Fatal("dialogue missing")
	}
	to, ok := pl.Lookup("assets/operator.aedialogue")
	if !ok {
		t.Fatal("replacement missing")
	}
	scene := ctx.Doc()
	disk, err := pl.SourceBytes(original)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := pl.SourceBytes(original + ".meta")
	if err != nil {
		t.Fatal(err)
	}
	initial := []string{"Repairs"}
	if extension {
		initial = append(initial, "backup")
	}
	ctx.Open(context.SourceFieldAt(original, 2, 3))
	s.Step()
	doc := ctx.Docs.Script(original)
	if doc == nil {
		t.Fatal("did not open in Code")
	}
	expectedCursor := doc.Code.LineStart(1) + 2
	if live {
		const note = "// запись\n"
		doc.Code.Replace(0, 0, note)
		expectedCursor += len(note)
		s.Step()
		td, ok := ctx.Scene().Registry().ByName("signal.radio.Receiver")
		if !ok {
			t.Fatal("missing receiver")
		}
		fd, ok := td.Field("Contact")
		if !ok {
			t.Fatal("missing contact")
		}
		node := ctx.Scene().ID(ctx.Scene().Find(ctx.Scene().Root(), "Receiver"))
		if err := ctx.Props().Set(nil, []ids.NodeID{node}, td.ID, fd.ID, schema.Asset(from)); err != nil {
			t.Fatal(err)
		}
		initial = append(initial, "Contact")
	}
	draft := bytes.Clone(doc.Code.Bytes())
	if doc.Code.Cursor() != expectedCursor {
		t.Fatalf("Code selection after edit %d, want %d", doc.Code.Cursor(), expectedCursor)
	}
	sites := func(id ids.AssetID, fields []string) {
		t.Helper()
		var actual []string
		for _, hit := range g.Find(id) {
			if hit.Ref.Path != scene.Path {
				continue
			}
			for _, place := range hit.Places {
				actual = append(actual, place.Field)
			}
		}
		slices.Sort(actual)
		want := slices.Clone(fields)
		slices.Sort(want)
		if !slices.Equal(actual, want) {
			t.Fatalf("uses %v, expected %v", actual, want)
		}
	}
	pathAt := func(path string) {
		t.Helper()
		if g.Source(from).Path != path || ctx.Docs.Script(path) != doc || doc.Path != path || doc.Dirty() != live || !bytes.Equal(doc.Code.Bytes(), draft) || doc.Code.Cursor() != expectedCursor {
			t.Fatalf("lost Code state for %s: %s dirty %v cursor %d", path, doc.Path, doc.Dirty(), doc.Code.Cursor())
		}
		if _, ok := s.App.Workspace().Panel(scripteditor.PanelID(path)); !ok {
			t.Fatal("missing Code tab", path)
		}
		for _, p := range []string{original, moved, renamed} {
			id, ok := pl.Lookup(p)
			if p == path {
				if !ok || id != from {
					t.Fatal("lost identity", p, id)
				}
				for ext, want := range map[string][]byte{"": disk, ".meta": meta} {
					data, err := pl.SourceBytes(path + ext)
					if err != nil || !bytes.Equal(data, want) {
						t.Fatal("contents changed", p+ext, err)
					}
				}
			} else {
				if ok || ctx.Docs.Script(p) != nil {
					t.Fatal("stale alias", p)
				}
				for _, ext := range []string{"", ".meta"} {
					if _, err := os.Stat(pl.Abs(p + ext)); !os.IsNotExist(err) {
						t.Fatal("stale file", p+ext, err)
					}
				}
			}
		}
	}
	pathAt(original)
	for _, op := range []assetops.FileOp{{ID: from, From: original, To: moved}, {ID: from, From: moved, To: renamed}} {
		if err := g.Files.Apply(ctx, []assetops.FileOp{op}); err != nil {
			t.Fatal(err)
		}
		pathAt(op.To)
		sites(from, initial)
	}
	for _, path := range []string{moved, original} {
		if err := g.Files.Undo(ctx); err != nil {
			t.Fatal(err)
		}
		pathAt(path)
		sites(from, initial)
	}
	for _, path := range []string{moved, renamed} {
		if err := g.Files.Redo(ctx); err != nil {
			t.Fatal(err)
		}
		pathAt(path)
		sites(from, initial)
	}
	version := scene.History.Version()
	if _, err := g.Replace(from, s.Project.MainScene); err == nil || scene.History.Version() != version {
		t.Fatal("incompatible replacement", err)
	}
	sites(from, initial)
	before := bytes.Clone(scene.PreviewBytes())
	job, err := g.Begin(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if rev, err := job.Preview(); err != nil || rev == "" {
		t.Fatal("preview", err)
	}
	if err := job.Rewrite(); err != nil {
		t.Fatal(err)
	}
	s.Step()
	if err := g.Finish(job); err != nil {
		t.Fatal(err)
	}
	after := bytes.Clone(scene.PreviewBytes())
	if bytes.Equal(before, after) {
		t.Fatal("replacement unchanged")
	}
	all := []string{"Contact", "Repairs"}
	if extension {
		all = append(all, "backup")
	}
	sites(to, all)
	sites(from, nil)
	if err := scene.History.Undo(); err != nil || !bytes.Equal(scene.PreviewBytes(), before) || scene.Dirty() != live {
		t.Fatal("undo", err)
	}
	sites(from, initial)
	if err := scene.History.Redo(); err != nil || !bytes.Equal(scene.PreviewBytes(), after) {
		t.Fatal("redo", err)
	}
	sites(to, all)
	sites(from, nil)
	pathAt(renamed)
	for _, action := range []string{"move", "rename", "valid", "incompatible"} {
		t.Logf("relocation %s/%s checked", name, action)
	}
}

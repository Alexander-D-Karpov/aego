package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/refs"
)

func referencedPair(t *testing.T, ctx *context.Editor) (scene, dep, other ids.AssetID) {
	t.Helper()
	create := func(rel string, data []byte) ids.AssetID {
		t.Helper()
		id, err := assetops.CreateFile(ctx, rel, data)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	dep = create("assets/first.png", testPNG(t, 12, 12))
	other = create("assets/second.png", testPNG(t, 16, 12))
	scene = create("scenes/refs.aescene", []byte(fmt.Sprintf(`scene version=1 {
  node "14d20000000000000000000000000002" name="Image" {
    component "engine.SpriteRenderer" { sprite=asset("%s") }
  }
}`, dep.String())))
	return scene, dep, other
}

func TestReferrersAndReplace(t *testing.T) {
	_, ctx := openEditor(t)
	scene, dep, other := referencedPair(t, ctx)
	svc := refs.New(ctx)
	found := false
	for _, r := range svc.Referrers(dep) {
		found = found || r.Asset == scene
	}
	if !found {
		t.Fatal("the scene must be listed as a referrer")
	}
	hits := svc.Find(dep)
	for _, h := range hits {
		if h.Ref.Asset == scene && len(h.Places) == 0 {
			t.Fatal("a referrer must show where the reference is")
		}
	}
	rel, _ := ctx.Pipeline.PathOf(scene)
	job, err := svc.Replace(dep, other)
	if err != nil {
		t.Fatal(err)
	}
	if len(job.Changed()) == 0 {
		t.Fatal("the scene file must be rewritten")
	}
	data, _ := os.ReadFile(ctx.Pipeline.Abs(rel))
	if strings.Contains(string(data), dep.String()) || !strings.Contains(string(data), other.String()) {
		t.Fatal("the reference was not replaced in the file")
	}
	if _, err := os.Stat(filepath.Join(ctx.Project.Root, filepath.FromSlash(job.Backup), filepath.FromSlash(rel))); err != nil {
		t.Fatalf("no backup of %s: %v", rel, err)
	}
	for _, r := range svc.Referrers(dep) {
		if r.Asset == scene {
			t.Fatal("after reimport the scene no longer depends on the old asset")
		}
	}
}

func TestDeleteBuriesAndResolverSuggests(t *testing.T) {
	_, ctx := openEditor(t)
	scene, dep, _ := referencedPair(t, ctx)
	rel, _ := ctx.Pipeline.PathOf(dep)
	data, err := os.ReadFile(ctx.Pipeline.Abs(rel))
	if err != nil {
		t.Fatal(err)
	}
	if err := assetops.Delete(ctx, []ids.AssetID{dep}); err != nil {
		t.Fatal(err)
	}
	g, ok := ctx.Pipeline.Grave(dep)
	if !ok || g.Path != rel {
		t.Fatalf("grave = %+v, %v", g, ok)
	}
	svc := refs.New(ctx)
	var miss *refs.Missing
	for _, m := range svc.MissingAssets() {
		if m.ID == dep {
			miss = &m
		}
	}
	if miss == nil || !miss.Buried || len(miss.Refs) == 0 || miss.Refs[0].Asset != scene {
		t.Fatalf("missing = %+v", miss)
	}
	copyRel := strings.TrimSuffix(rel, filepath.Ext(rel)) + "-restored" + filepath.Ext(rel)
	if _, err := assetops.CreateFile(ctx, copyRel, data); err != nil {
		t.Fatal(err)
	}
	assertSuggestion := func(want ids.AssetID) {
		t.Helper()
		for _, m := range svc.MissingAssets() {
			if m.ID == dep {
				if m.Suggest != want {
					t.Fatalf("suggestion = %v, want %v", m.Suggest, want)
				}
				return
			}
		}
		t.Fatal("missing reference disappeared without replacement")
	}
	assertSuggestion(ids.AssetID{})
	sameName, err := assetops.CreateFile(ctx, rel, data)
	if err != nil {
		t.Fatal(err)
	}
	if sameName == dep {
		t.Fatal("reused deleted asset ID")
	}
	assertSuggestion(sameName)
}

func TestMixedReferenceReplacementChecksEveryRevision(t *testing.T) {
	_, ctx := openEditor(t)
	scene, from, to := referencedPair(t, ctx)
	path, _ := ctx.Pipeline.PathOf(scene)
	before, err := os.ReadFile(ctx.Pipeline.Abs(path))
	if err != nil {
		t.Fatal(err)
	}
	const other = "scenes/also.aescene"
	if _, err := assetops.CreateFile(ctx, other, before); err != nil {
		t.Fatal(err)
	}
	d, err := ctx.Docs.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	svc := refs.New(ctx)
	changed := func(id ids.AssetID) {
		t.Helper()
		deps, err := svc.Requires(scene)
		if err != nil || len(deps) != 1 || deps[0].Ref.Asset != id || len(deps[0].Places) != 1 || deps[0].Places[0].Field != "sprite" || deps[0].Dirty != d.Dirty() {
			t.Fatalf("outgoing dependencies %v %v", deps, err)
		}
		for _, target := range []ids.AssetID{from, to} {
			hits := svc.Find(target)
			if target == id && len(hits) != 2 || target != id && len(hits) != 0 {
				t.Fatalf("wrong users of %s: %v", target, hits)
			}
		}
		file, err := os.ReadFile(ctx.Pipeline.Abs(other))
		if err != nil || !strings.Contains(string(file), id.String()) || !strings.Contains(string(d.PreviewBytes()), id.String()) {
			t.Fatalf("expected %s on disk and in scene: %s %s %v", id, file, d.PreviewBytes(), err)
		}
	}
	plan, err := svc.Begin(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Rewrite(); err != nil {
		t.Fatal(err)
	}
	changed(from)
	if d.Dirty() {
		t.Fatal("worker mutated scene")
	}
	if err := os.WriteFile(ctx.Pipeline.Abs(other), append(before, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	if err := svc.Finish(plan); err == nil || d.Dirty() || d.History.CanUndo() {
		t.Fatalf("stale finish changed history: %v", err)
	}
	changed(from)
	if _, err := svc.Replace(from, to); err != nil {
		t.Fatal(err)
	}
	changed(to)
	if err := d.History.Undo(); err != nil || d.Dirty() {
		t.Fatal(err)
	}
	changed(from)
	if err := d.History.Redo(); err != nil || !d.Dirty() {
		t.Fatal(err)
	}
	changed(to)
}

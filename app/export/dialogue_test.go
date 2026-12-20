package export

import (
	"fmt"
	"testing"

	"aego/asset"
	dialogueimport "aego/asset/importers/dialogue"
	"aego/asset/importers/scenefile"
	"aego/asset/importers/uidoc"
	"aego/asset/pipeline"
	"aego/core/ids"
	"aego/core/log"
	"aego/format/dialogue"
	"aego/project"
)

func TestDialogueReleaseDependencies(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Dispatch", false)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, src string) { t.Helper(); writeMaterialExportSource(t, p.Root, path, src) }
	const script = "assets/relay.aedialogue"
	const screen = "assets/answers.aeui"
	const scene = "scenes/main.aescene"
	root, graph := ids.NewAssetID(), ids.NewAssetID()
	write(script+".meta", fmt.Sprintf(`meta version=1 {id=%q importer="dialogue" importerVersion=1 settings {}}`, graph.String()))
	write(screen+".meta", fmt.Sprintf(`meta version=1 {id=%q importer="uidoc" importerVersion=1 settings {}}`, root.String()))
	const panel = `ui version=1 {
  root=node("17000000000000000000000000000001")
  size=[640,360]
  button "Answer" version=1 id=node("17000000000000000000000000000001") {action="yes"}
 }`
	write(screen, panel)
	write(scene, fmt.Sprintf(`scene version=1 {
  node "16500000000000000000000000000001" name="Radio" {
   component "gameui.UIRoot" version=1 {document=asset(%q)}
  }
 }`, root.String()))
	const src = `dialogue version=1 {
 screen=asset(%q)
 entry id="root" {name="radio" next={id="link" to="done"}}
 end id="done" {result="connected"}
 }`
	write(script, fmt.Sprintf(src, root.String()))
	registry := pipeline.NewImporterRegistry()
	for _, imp := range []pipeline.Importer{dialogueimport.Importer{}, uidoc.Importer{}, scenefile.NewScene()} {
		if err = registry.Register(imp); err != nil {
			t.Fatal(err)
		}
	}
	pl, err := pipeline.Open(p, registry, log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	if _, _, err = pl.Scan(); err != nil {
		t.Fatal(err)
	}
	importCurrent := func() *Snapshot {
		t.Helper()
		batch, e := pl.ImportAll()
		if e != nil || len(batch.Failed) != 0 || len(batch.Retry) != 0 {
			t.Fatal(e, batch)
		}
		p.MainScene, _ = pl.Lookup(scene)
		return Take(pl)
	}
	check := func(s *Snapshot, broken bool) {
		t.Helper()
		ds := Check(p, s, "release", false)
		if broken && !hasExportError(ds, asset.CodeDialogue, "") || !broken && Blocking(ds) > 0 {
			t.Fatalf("expected dialogue error %v, got %+v", broken, ds)
		}
	}
	old := importCurrent()
	check(old, false)
	e, ok := old.idx.Lookup(graph)
	if !ok || e.Kind != asset.ArtDialogue || len(e.Deps) != 1 || e.Deps[0] != root {
		t.Fatal("missing graph dependency", e)
	}
	blob, ok := (&resolver{s: old}).Dialogue(graph)
	if !ok {
		t.Fatal("cannot resolve dialogue")
	}
	g, err := dialogue.Decode(blob, script)
	if err != nil || g.Screen() != root {
		t.Fatal(err)
	}
	write(script, "broken")
	check(old, true)
	write(script, fmt.Sprintf(src, root.String()))
	write(screen, "broken")
	check(old, true)
	write(screen, panel)
	check(importCurrent(), false)
	write(script, fmt.Sprintf(src, p.MainScene.String()))
	check(importCurrent(), true)
}

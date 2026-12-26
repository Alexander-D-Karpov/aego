package export

import (
	"fmt"
	"image/color"
	"slices"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/animclip"
	dialogueimport "go.akarpov.ru/aego/asset/importers/dialogue"
	"go.akarpov.ru/aego/asset/importers/scenefile"
	"go.akarpov.ru/aego/asset/importers/texture"
	"go.akarpov.ru/aego/asset/importers/uidoc"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/project"
)

func TestDialogueReleaseDependencies(t *testing.T) {
	p, err := project.Create(t.TempDir(), "Dispatch", false)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, src string) { t.Helper(); writeMaterialExportSource(t, p.Root, path, src) }
	const script = "assets/relay.aedialogue"
	const image = "assets/z-expression.png"
	const clip = "assets/listen.aeanim"
	frame, expression := ids.NewAssetID(), ids.NewAssetID()
	write(image+".meta", fmt.Sprintf(`meta version=1 {id=%q importer="texture" importerVersion=6 settings {}}`, frame.String()))
	write(clip+".meta", fmt.Sprintf(`meta version=1 {id=%q importer="animclip" importerVersion=1 settings {}}`, expression.String()))
	materialDependencyPNG(t, p, image, color.NRGBA{R: 180, A: 255})
	write(clip, fmt.Sprintf(`anim version=1 length=1 {frames "" fps=1 {sprites=[asset(%q)]}}`, frame.String()))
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
	src := `dialogue version=1 {
 speakers=[{id="mira" name="radio.operator" position="left" portraits=[
   {emotion="neutral" sprite=asset("` + frame.String() + `") clip=asset("` + expression.String() + `")}
 ]}]
 screen=asset(%q)
 entry id="root" {name="radio" next={id="link" to="done"}}
 end id="done" {result="connected"}
 }`
	write(script, fmt.Sprintf(src, root.String()))
	registry := pipeline.NewImporterRegistry()
	for _, imp := range []pipeline.Importer{dialogueimport.Importer{}, uidoc.Importer{}, scenefile.NewScene(), animclip.New(), texture.New()} {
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
	if !ok || e.Kind != asset.ArtDialogue || len(e.Deps) != 3 || !slices.Contains(e.Deps, root) || !slices.Contains(e.Deps, expression) || !slices.Contains(e.Deps, frame) {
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
	materialDependencyPNG(t, p, image, color.NRGBA{G: 90, A: 255})
	check(old, true)
	old = importCurrent()
	check(old, false)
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

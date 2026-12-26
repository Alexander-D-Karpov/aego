package export

import (
	"fmt"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/importers/scenefile"
	uiimport "go.akarpov.ru/aego/asset/importers/uidoc"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/project"
)

func TestScreenExportRequiresCurrentSourceGraph(t *testing.T) {
	for _, panel := range []string{"assets/panel.aeui", "assets/z-panel.aeui"} {
		t.Run(panel, func(t *testing.T) { checkScreenSourceGraph(t, panel) })
	}
}

func checkScreenSourceGraph(t *testing.T, panel string) {
	p, err := project.Create(t.TempDir(), "Screen export", false)
	if err != nil {
		t.Fatal(err)
	}
	root, child := ids.NewAssetID(), ids.NewAssetID()
	const screen = "assets/screen.aeui"
	const template = `ui version=1 {
  root=node("17000000000000000000000000000001")
  size=[640,360]
  %s "Main" version=1 id=node("17000000000000000000000000000001") { %s }
 }`
	include := func(id ids.AssetID) string {
		return fmt.Sprintf(template, "include", fmt.Sprintf("document=asset(%q)", id.String()))
	}
	write := func(name, source string) { writeMaterialExportSource(t, p.Root, name, source) }
	for name, id := range map[string]ids.AssetID{screen: root, panel: child} {
		write(name+".meta", fmt.Sprintf(`meta version=1 { id=%q importer="uidoc" importerVersion=1 settings {} }`, id.String()))
	}
	write(panel, fmt.Sprintf(template, "button", `action="select"`))
	write(screen, include(child))
	write("scenes/main.aescene", fmt.Sprintf(`scene version=1 {
  node "16500000000000000000000000000001" name="Menu" {
   component "gameui.UIRoot" version=1 { document=asset(%q) }
  }
 }`, root.String()))
	imps := pipeline.NewImporterRegistry()
	for _, imp := range []pipeline.Importer{uiimport.Importer{}, scenefile.NewScene()} {
		if err = imps.Register(imp); err != nil {
			t.Fatal(err)
		}
	}
	pl, err := pipeline.Open(p, imps, log.Nop())
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	if _, _, err = pl.Scan(); err != nil {
		t.Fatal(err)
	}
	run := func() {
		t.Helper()
		batch, err := pl.ImportAll()
		if err != nil || len(batch.Failed) != 0 || len(batch.Retry) != 0 {
			t.Fatalf("import: %v %+v", err, batch)
		}
	}
	run()
	p.MainScene, _ = pl.Lookup("scenes/main.aescene")
	old := Take(pl)
	check := func(s *Snapshot, fail bool) {
		t.Helper()
		problems := Check(p, s, "release", false)
		if fail && !hasExportError(problems, gameui.CodeDocument, "") || !fail && Blocking(problems) > 0 {
			t.Fatalf("expected GUI001=%v, got %+v", fail, problems)
		}
	}
	check(old, false)
	e, _ := old.idx.Lookup(root)
	if e == nil || e.Kind != asset.ArtUIDocument || len(e.Deps) != 1 || e.Deps[0] != child {
		t.Fatal("missing include edge")
	}
	write(panel, "broken")
	check(old, true)
	write(panel, fmt.Sprintf(template, "button", `action="other"`))
	run()
	check(old, true)
	check(Take(pl), false)
	write(panel, include(root))
	batch, err := pl.ImportAll()
	if err != nil || len(batch.Failed) != 0 || len(batch.Retry) != 0 {
		t.Fatalf("cycle import: %v %+v", err, batch)
	}
	check(Take(pl), true)
}

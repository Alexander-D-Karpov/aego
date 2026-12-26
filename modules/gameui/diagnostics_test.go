package gameui

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/uidoc"
)

func TestScreenAuthoringDiagnostics(t *testing.T) {
	read := func(file string) []byte {
		t.Helper()
		data, err := os.ReadFile("testdata/broken/" + file)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	doc, err := uidoc.Parse(read("cycle.aeui"), "cycle.aeui")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ids.ParseAssetID("14f300000000000000000000000000ff")
	type source struct {
		asset.DataSource
		*testMount
	}
	reports := checkDocument(&module.AssetCheck{ID: id, Path: "cycle.aeui", Data: source{testMount: &testMount{id: id, blob: doc.Binary()}}})
	if len(reports) != 1 || reports[0].Code != CodeDocument || !reports[0].BlocksPlay || reports[0].Subject.Asset != id || !strings.Contains(reports[0].Message, "cycle") {
		t.Fatalf("wrong cycle diagnostic %+v", reports)
	}
	bad := read("form.aeloc")
	if _, err = locales.Parse(bad); err == nil || !strings.Contains(err.Error(), "menu.resume: source needs other form") {
		t.Fatal("form", err)
	}
	table, err := locales.Parse(bytes.Replace(bad, []byte("wrong"), []byte("other"), 1))
	if err != nil {
		t.Fatal(err)
	}
	h, _, s := controls(t, string(read("lost.aeui")))
	if issue := h.Elements(s.node)[1].Issue; !strings.Contains(issue, "gameui.UIRoot.lost") {
		t.Fatalf("lost binding %q", issue)
	}
	var view Preview
	defer view.Close()
	view.Configure(PreviewOptions{Catalog: i18n.NewGameCatalog(table), Language: "en"})
	if _, err = view.Draw(nil, mathx.Rect{W: 400, H: 240}, 1, nil, s.template, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	matched := map[string]bool{}
	for _, i := range view.AuditText() {
		if i.Reason == "missing" && i.Key == "menu.missing" && strings.HasSuffix(i.Element, "03") {
			matched["missing"] = true
		}
		if i.Reason == "overflow" && i.Key == "menu.resume" && strings.HasSuffix(i.Element, "04") && i.Available < i.Actual {
			matched["overflow"] = true
		}
	}
	if len(matched) != 2 {
		t.Fatalf("missing message or clipped text not detected: %+v", view.AuditText())
	}
}

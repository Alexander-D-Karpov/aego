package editor

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/ui/widgets"
)

type localePanel struct {
	table          *locales.Prepared
	catalog        *i18n.GameCatalog
	language       string
	expansion      int
	rtl            bool
	sourceRevision uint32
	loadedCatalog  bool
	localeErr      error
}

func (v *screenView) localize(o *gameui.PreviewOptions) {
	if v.ed.Loader == nil {
		return
	}
	gen := v.ed.Loader.Generation()
	if gen != v.sourceRevision || !v.loadedCatalog {
		v.sourceRevision = gen
		v.loadedCatalog = true
		table, err := asset.ProjectCatalog(v.ed.Loader)
		v.localeErr = err
		if err == nil {
			v.table = table
			v.catalog = nil
			if table != nil {
				v.catalog = i18n.NewGameCatalog(table)
				if !table.Graph.Has(v.language) {
					v.language = table.Default
				}
			}
		}
	}
	o.Catalog = v.catalog
	o.Language = v.language
	o.Pseudo = locales.Pseudo{Expansion: []int{0, 30, 100}[v.expansion], RTL: v.rtl}
}

func (p fields) languageOptions() {
	if p.localeErr != nil {
		widgets.LabelWrapped(p.ui, p.localeErr.Error(), true)
	}
	if p.table == nil {
		return
	}
	var names []string
	for _, l := range p.table.Languages {
		names = append(names, l.Tag)
	}
	p.language, _ = p.options("language", i18n.Tr("editor.gameui.language", "Language"), p.language, names...)
	widgets.Combo(p.ui, p.ui.ID("expansion"), widgets.Field(p.ui, i18n.Tr("editor.gameui.stretch", "Pseudo-localization")), &p.expansion, []string{"0%", "+30%", "+100%"}, false)
	widgets.Checkbox(p.ui, i18n.Tr("editor.gameui.rtl", "Right to left"), &p.rtl)
}

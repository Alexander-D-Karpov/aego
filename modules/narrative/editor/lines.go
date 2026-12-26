package editor

import (
	"fmt"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	editorctx "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type scriptRow struct {
	owner, id, key string
}
type lineSheet struct {
	rows       []scriptRow
	byOwner    map[string][]string
	names      map[string]string
	visible    bool
	scroll     float32
	bar        widgets.ScrollState
	table      *locales.Prepared
	normalized map[int][]string
	catalog    ids.AssetID
	live       *document.AssetDocument
	rev        uint64
	generation uint32
	loaded     bool
	issue      error
}

func (s *lineSheet) index(root *aetext.Node) {
	s.rows = nil
	s.byOwner = make(map[string][]string)
	s.names = make(map[string]string)
	roles, _ := root.Field("speakers")
	for _, r := range roles.List {
		role := &aetext.Node{Fields: r.Obj}
		s.names[stringValue(role, "id")] = stringValue(role, "name")
	}
	for _, n := range root.Blocks {
		owner := attr(n)
		add := func(target *aetext.Node, field string) {
			if key := stringValue(target, field); key != "" {
				s.rows = append(s.rows, scriptRow{owner, attr(target), key})
				s.byOwner[owner] = append(s.byOwner[owner], key)
			}
		}
		if n.Head == "line" {
			add(n, "text")
			if name := s.names[stringValue(n, "speaker")]; name != "" {
				s.byOwner[owner] = append(s.byOwner[owner], name)
			}
		}
		for _, o := range n.Blocks {
			add(o, "text")
			add(o, "reason")
		}
	}
}

func (s *lineSheet) match(owner, query string) bool {
	if s.table == nil {
		return false
	}
	for _, key := range s.byOwner[owner] {
		i, ok := s.table.Keys[key]
		if !ok {
			continue
		}
		terms, ok := s.normalized[i]
		if !ok {
			if s.normalized == nil {
				s.normalized = make(map[int][]string)
			}
			e := &s.table.Entries[i]
			terms = append(terms, strings.ToLower(e.Key()+" "+e.Note))
			for _, tr := range e.Translations {
				for _, form := range tr.Forms {
					terms = append(terms, strings.ToLower(form))
				}
			}
			s.normalized[i] = terms
		}
		for _, text := range terms {
			if strings.Contains(text, query) {
				return true
			}
		}
	}
	return false
}

func (s *lineSheet) translated(key, tag string) string {
	if s.table == nil {
		return "—"
	}
	if i, ok := s.table.Keys[key]; ok {
		e := &s.table.Entries[i]
		if text := e.Translations[tag].Forms[locales.Other]; text != "" {
			if p, ok := s.table.Patterns[text]; ok {
				if formatted, err := p.Format(tag, nil, locales.Pseudo{}); err == nil {
					text = formatted
				}
			}
			if e.Stale(tag, s.table.Default) {
				return "⟳ " + text
			}
			return text
		}
	}
	return "—"
}

func (v *graphView) reveal(id string) bool {
	v.refresh()
	if v.issue != nil {
		return false
	}
	if _, ok := v.index[id]; !ok {
		found := ""
		for _, r := range v.lines.rows {
			if r.id == id {
				found = r.owner
				break
			}
		}
		if found == "" {
			for _, n := range v.parsed.Blocks {
				if (n.Head == "line" || n.Head == "choice") && stringValue(n, "speaker") == id {
					found = attr(n)
					break
				}
			}
		}
		if found == "" {
			return false
		}
		id = found
	}
	v.runner = false
	v.panel.offset = 0
	v.focusCard(id)
	return true
}

func (v *graphView) readLanguages() {
	v.lines.readLanguages(v.ed)
}

func (s *lineSheet) readLanguages(ed *editorctx.Editor) {
	var gen uint32
	if ed.Loader != nil {
		gen = ed.Loader.Generation()
	}
	var live *document.AssetDocument
	for _, d := range ed.Docs.AssetDocuments() {
		if d.Kind == asset.ArtLocales && d.Source != nil {
			live = d
			break
		}
	}
	var rev uint64
	if live != nil {
		rev = live.Source.Code.Rev()
	}
	if s.loaded && s.generation == gen && s.live == live && s.rev == rev {
		return
	}
	s.loaded, s.generation, s.live, s.rev = true, gen, live, rev
	s.normalized = nil
	s.table, s.catalog, s.issue = nil, ids.AssetID{}, nil
	if live != nil {
		s.catalog = live.Asset
		s.table, s.issue = locales.Parse(live.Source.Code.Bytes())
		return
	}
	if ed.Loader == nil {
		return
	}
	s.table, s.issue = asset.ProjectCatalog(ed.Loader)
	if s.table != nil {
		ed.Loader.Index().Each(func(e *asset.Entry) {
			if e.Kind == asset.ArtLocales && !e.Missing {
				s.catalog = e.ID
			}
		})
	}
}

func (v *graphView) openKey(key string) {
	s := &v.lines
	if s.issue != nil {
		v.editErr = s.issue
		return
	}
	if s.catalog.IsZero() {
		v.editErr = fmt.Errorf("%s", i18n.Tr("editor.dialogue.no_catalog", "Create a translation catalog in Assets first."))
		return
	}
	d, err := v.ed.OpenAsset(s.catalog)
	if err == nil && (d.RevealElement == nil || !d.RevealElement(key)) {
		err = fmt.Errorf("%s %q", i18n.Tr("editor.dialogue.not_found", "No match for"), key)
	}
	v.editErr = err
}

func (v *graphView) drawLines(ui *core.Context, r mathx.Rect) {
	v.readLanguages()
	s := &v.lines
	ui.Rect(r, ui.Theme.Panel)
	h := ui.Theme.RowHeight + 3
	head := r
	head.W -= 14
	head.H = h - 3
	idCol := head
	idCol.W = head.W * .28
	keyCol := idCol
	keyCol.X += idCol.W + 3
	keyCol.W = head.W * .24
	en := keyCol
	en.X += keyCol.W + 5
	en.W = (head.X + head.W - en.X) * .5
	ru := en
	ru.X += en.W
	text := func(cell mathx.Rect, value string) {
		ui.TextIn(cell, widgets.Elide(ui, value, cell.W-4), ui.Theme.TextDim, core.AlignLeft)
	}
	text(idCol, i18n.Tr("editor.dialogue.select_line", "Select line"))
	text(keyCol, i18n.Tr("editor.dialogue.open_key", "Translation"))
	text(en, "EN")
	text(ru, "RU")
	r.Y += h
	r.H -= h
	if r.H <= 0 {
		return
	}
	if len(s.rows) == 0 {
		text(r, i18n.Tr("editor.dialogue.empty_lines", "Insert a line or choice to start the script."))
		return
	}
	total := float32(len(s.rows)) * h
	if ui.MouseOver(ui.ID("sheetArea"), r) {
		s.scroll -= ui.ScrollY(h * 2)
	}
	s.scroll = mathx.Clamp(s.scroll, 0, max(0, total-r.H))
	ui.PushClip(r)
	defer ui.PopClip()
	for i := int(s.scroll / h); i < len(s.rows); i++ {
		y := r.Y + float32(i)*h - s.scroll
		if y >= r.Y+r.H {
			break
		}
		line := &s.rows[i]
		idCol.Y, keyCol.Y, en.Y, ru.Y = y, y, y, y
		label := line.id
		if v.selected == line.owner {
			label = "› " + label
		}
		if widgets.ButtonRect(ui, ui.ID("row:"+line.id+":"+line.key), idCol, widgets.Elide(ui, label, idCol.W-10)) {
			v.reveal(line.id)
		}
		if widgets.ButtonRect(ui, ui.ID("translation:"+line.id+":"+line.key), keyCol, widgets.Elide(ui, line.key, keyCol.W-10)) {
			v.openKey(line.key)
		}
		text(en, s.translated(line.key, "en"))
		text(ru, s.translated(line.key, "ru"))
	}
	widgets.ScrollBar(ui, ui.ID("sheetScroll"), mathx.Rect{X: r.X + r.W - 10, Y: r.Y, W: 9, H: r.H}, &s.scroll, total, r.H, &s.bar)
}

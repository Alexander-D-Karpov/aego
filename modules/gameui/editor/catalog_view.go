package editor

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (v *catalogView) ask(title string, fields, values []string, fn func(*locales.Table, []string) error) {
	revision := v.rev
	v.ed.Ask(context.Question{Title: title, Fields: fields, Values: values, Buttons: []string{i18n.Tr("editor.gameui.confirm_edit", "Apply changes"), i18n.Tr("editor.art.cancel", "Cancel")}, Submit: func(input []string) {
		if v.rev != revision || len(input) != len(fields) {
			return
		}
		v.edit(func(t *locales.Table) error { return fn(t, input) })
	}})
}

func (v *catalogView) match(i int) bool {
	if !v.table.Matches(i, v.query) {
		return false
	}
	e := &v.table.Entries[i]
	tr, found := e.Translations[v.language]
	switch v.filter {
	case 1:
		return !found
	case 2:
		return v.index.Unused(e)
	case 3:
		return e.Stale(v.language, v.table.Default)
	case 4:
		return found && tr.State != locales.Ready
	case 5:
		for _, screen := range v.views {
			for _, issue := range screen.preview.AuditText() {
				if issue.Key == e.Key() {
					return true
				}
			}
		}
		return false
	}
	return true
}
func (v *catalogView) draw(f *services.Frame, r mathx.Rect) {
	v.refresh()
	ui := f.UI
	if v.problem != nil {
		widgets.LabelWrapped(ui, v.problem.Error(), true)
		return
	}
	if r.W < 160 || r.H < 100 {
		return
	}
	row := ui.Theme.RowHeight + 3
	part := func(n int, width float32) mathx.Rect {
		return mathx.Rect{X: r.X + float32(n)*width, Y: r.Y, W: width - 3, H: row - 3}
	}
	w := r.W / 3
	if changed, _ := widgets.TextFieldRect(ui, ui.ID("query"), part(0, w), &v.query, true); changed {
		v.scroll = 0
	}
	labels := []string{i18n.Tr("editor.gameui.all_keys", "All keys"), i18n.Tr("editor.gameui.missing", "Missing"), i18n.Tr("editor.gameui.unused", "No known uses"), i18n.Tr("editor.gameui.stale", "Out of date"), i18n.Tr("editor.gameui.not_ready", "Needs review"), i18n.Tr("editor.gameui.preview_issues", "Preview issues")}
	if widgets.Combo(ui, ui.ID("filter"), part(1, w), &v.filter, labels, false) {
		v.scroll = 0
	}
	tags := make([]string, len(v.table.Languages))
	for i, l := range v.table.Languages {
		tags[i] = l.Tag
	}
	current := max(0, slices.Index(tags, v.language))
	if widgets.Combo(ui, ui.ID("target"), part(2, w), &current, tags, false) {
		v.language = tags[current]
	}
	r.Y += row
	r.H -= row
	w = r.W / 4
	if widgets.ButtonRect(ui, ui.ID("add"), part(0, w), i18n.Tr("editor.gameui.add_key", "Add key")) {
		v.ask(i18n.Tr("editor.gameui.add_key", "Add key"), []string{i18n.Tr("editor.gameui.domain", "Domain"), i18n.Tr("editor.gameui.key", "Key"), i18n.Tr("editor.gameui.context", "Context"), v.table.Default, i18n.Tr("editor.gameui.count_param", "Count parameter (optional)")}, []string{"menu", "", "", "", ""}, func(t *locales.Table, a []string) error {
			if err := t.Add(a[0], a[1], a[2], ""); err != nil {
				return err
			}
			index := len(t.Entries) - 1
			if a[4] != "" {
				t.Entries[index].Count = a[4]
				t.Entries[index].Params = []locales.Param{{Name: a[4], Type: locales.Number}}
			}
			return t.Set(index, t.Default, locales.Other, a[3], locales.Ready)
		})
	}
	if widgets.ButtonRect(ui, ui.ID("language"), part(1, w), i18n.Tr("editor.gameui.add_language", "Add language")) {
		v.ask(i18n.Tr("editor.gameui.add_language", "Add language"), []string{i18n.Tr("editor.gameui.language", "Language"), i18n.Tr("editor.gameui.fallback", "Fallback tags (comma separated)")}, []string{"", ""}, func(t *locales.Table, a []string) error {
			if err := t.AddLanguage(a[0]); err != nil {
				return err
			}
			if a[1] != "" {
				for s := range strings.SplitSeq(a[1], ",") {
					l := &t.Languages[len(t.Languages)-1]
					l.Fallback = append(l.Fallback, strings.TrimSpace(s))
				}
			}
			return nil
		})
	}
	if widgets.ButtonRect(ui, ui.ID("bulk"), part(2, w), i18n.Tr("editor.gameui.fill_drafts", "Fill drafts")) {
		v.edit(func(t *locales.Table) error {
			for i, e := range t.Entries {
				if _, ok := e.Translations[v.language]; !ok && v.match(i) {
					src := e.Translations[t.Default]
					e.Translations[v.language] = locales.Translation{State: locales.Draft, Source: src.Revision, Revision: 1, Forms: maps.Clone(src.Forms)}
				}
			}
			return nil
		})
	}
	if widgets.ButtonRect(ui, ui.ID("scan"), part(3, w), i18n.Tr("editor.gameui.scan", "Find uses")) {
		v.issue = nil
		v.scan()
	}
	r.Y += row
	r.H -= row
	w = r.W / 3
	formats := []string{"csv", "json", "po"}
	widgets.Combo(ui, ui.ID("format"), part(0, w), &v.format, formats, false)
	if widgets.ButtonRect(ui, ui.ID("export"), part(1, w), i18n.Tr("editor.gameui.export", "Export copy")) {
		v.exchange(formats[v.format], true)
	}
	if widgets.ButtonRect(ui, ui.ID("import"), part(2, w), i18n.Tr("editor.gameui.import", "Preview import")) {
		v.exchange(formats[v.format], false)
	}
	r.Y += row
	r.H -= row
	msg := v.note
	if v.issue != nil {
		msg = v.issue.Error()
	} else if v.doc.Source.Conflict {
		msg = i18n.Tr("editor.gameui.catalog_conflict", "The file changed on disk. Resolve the conflict before editing.")
	} else if len(v.index.Missing) > 0 {
		u := v.index.Missing[0]
		msg = fmt.Sprintf("%s · %s · %s", i18n.Tr("editor.gameui.missing", "Missing"), u.Key, u.Path)
	}
	if msg != "" {
		ui.TextIn(part(0, r.W), msg, ui.Theme.Warn, core.AlignLeft)
		r.Y += row
		r.H -= row
	}
	left, right := r, r
	left.W = r.W * .55
	right.X = left.X + left.W + 6
	right.W = r.W - left.W - 6
	if r.W < 630 {
		left.W = r.W
		left.H = r.H * .42
		right = r
		right.Y += left.H + 6
		right.H -= left.H + 6
	}
	v.grid(ui, left, row)
	v.detail(ui, right, row)
}

func (v *catalogView) grid(ui *core.Context, r mathx.Rect, row float32) {
	if r.H < row {
		return
	}
	var visible []int
	for i := range v.table.Entries {
		if v.match(i) {
			visible = append(visible, i)
		}
	}
	content := float32(len(visible)) * row
	view := r.H - row
	if r.Contains(ui.Mouse()) {
		v.scroll -= ui.ScrollY(3 * row)
	}
	v.scroll = mathx.Clamp(v.scroll, 0, max(0, content-view))
	if content > view {
		widgets.ScrollBar(ui, ui.ID("scroll"), mathx.Rect{X: r.X + r.W - 10, Y: r.Y + row, W: 10, H: view}, &v.scroll, content, view, &v.bar)
		r.W -= 11
	}
	cols := []string{v.table.Default}
	if v.language != v.table.Default {
		cols = append(cols, v.language)
	}
	for _, l := range v.table.Languages {
		if !slices.Contains(cols, l.Tag) && float32(len(cols)+2)*132 < r.W {
			cols = append(cols, l.Tag)
		}
	}
	cell := func(i int, y float32) mathx.Rect {
		w := r.W / float32(len(cols)+1)
		return mathx.Rect{X: r.X + w*float32(i), Y: y, W: w - 2, H: row - 2}
	}
	ui.TextIn(cell(0, r.Y), fmt.Sprintf("%s (%d)", i18n.Tr("editor.gameui.key", "Key"), len(visible)), ui.Theme.TextDim, core.AlignLeft)
	for j, tag := range cols {
		ui.TextIn(cell(j+1, r.Y), tag, ui.Theme.TextDim, core.AlignLeft)
	}
	r.Y += row
	r.H = view
	ui.PushClip(r)
	defer ui.PopClip()
	for j := int(v.scroll / row); j < len(visible); j++ {
		y := r.Y + float32(j)*row - v.scroll
		if y >= r.Y+r.H {
			break
		}
		i := visible[j]
		e := v.table.Entries[i]
		ui.PushID(e.ID)
		key := cell(0, y)
		if widgets.ButtonRect(ui, ui.ID("key"), key, widgets.Elide(ui, e.Key(), key.W-2*ui.Theme.Padding)) {
			v.selected = i
			v.details = 0
			v.form = locales.Other
		}
		for k, tag := range cols {
			tr, ok := e.Translations[tag]
			text, found := tr.Forms[locales.Other]
			if !ok {
				text = "—"
			} else if !found {
				text = "…"
			} else if text == "" {
				text = "“”"
			}
			if ok && (tr.State != locales.Ready || e.Stale(tag, v.table.Default)) {
				text = "! " + text
			}
			slot := cell(k+1, y)
			label := strings.ReplaceAll(text, "\n", ` \n `)
			if widgets.ButtonRect(ui, ui.ID(tag), slot, widgets.Elide(ui, label, slot.W-2*ui.Theme.Padding)) {
				v.selected = i
				v.language = tag
				v.details = 0
				v.form = locales.Other
			}
		}
		if v.selected == i {
			ui.List().RectOutline(mathx.Rect{X: r.X, Y: y, W: r.W, H: row - 2}, ui.Theme.Accent, 1)
		}
		ui.PopID()
	}
}

func (v *catalogView) detail(ui *core.Context, r mathx.Rect, row float32) {
	if r.H < row {
		return
	}
	if r.Contains(ui.Mouse()) {
		v.details -= ui.ScrollY(3 * row)
	}
	v.details = mathx.Clamp(v.details, 0, max(0, v.height-r.H))
	if v.height > r.H {
		widgets.ScrollBar(ui, ui.ID("more"), mathx.Rect{X: r.X + r.W - 10, Y: r.Y, W: 10, H: r.H}, &v.details, v.height, r.H, &v.side)
		r.W -= 11
	}
	ui.PushClip(r)
	defer ui.PopClip()
	r.Y -= v.details
	ui.Region(r)
	defer ui.PopCursor()
	defer func() { v.height = ui.Cursor().Y - r.Y + ui.Theme.Padding }()
	if p := v.plan; p != nil {
		widgets.LabelWrapped(ui, fmt.Sprintf("+%d   ~ %d   = %d   ! %d", p.Added, p.Replaced, p.Skipped, p.Conflicts), false)
		if p.Conflicts == 0 && widgets.Button(ui, i18n.Tr("editor.gameui.apply_import", "Apply import")) {
			v.applyPlan()
		}
		if widgets.Button(ui, i18n.Tr("editor.art.cancel", "Cancel")) {
			v.plan = nil
		}
		for _, c := range p.Changes {
			if c.Action != "skip" {
				widgets.LabelWrapped(ui, c.Action+"  "+c.Key+" · "+c.Locale, c.Action == "conflict")
			}
		}
		return
	}
	if len(v.table.Entries) == 0 {
		return
	}
	index, tag := v.selected, v.language
	e := v.table.Entries[index]
	ui.PushID(e.ID + tag)
	defer ui.PopID()
	widgets.LabelWrapped(ui, e.Key(), false)
	forms := []string{locales.Other}
	if e.Count != "" {
		forms = append(forms, "zero", "one", "two", "few", "many")
		j := max(0, slices.Index(forms, v.form))
		if widgets.Combo(ui, ui.ID("form"), widgets.Field(ui, e.Count), &j, forms, false) {
			v.form = forms[j]
		}
	} else {
		v.form = locales.Other
	}
	tr := e.Translations[tag]
	source := e.Translations[v.table.Default]
	original, ok := source.Forms[v.form]
	if !ok {
		original = source.Forms[locales.Other]
	}
	widgets.LabelWrapped(ui, v.table.Default+" · "+original, false)
	text, exists := tr.Forms[v.form]
	if !exists {
		widgets.LabelDim(ui, i18n.Tr("editor.gameui.missing", "Missing"))
	}
	value := strconv.Quote(text)
	value = value[1 : len(value)-1]
	if _, done := widgets.TextFieldRect(ui, ui.ID("value"+v.form), widgets.Field(ui, tag), &value, false); done {
		decoded, err := strconv.Unquote("\"" + value + "\"")
		if err != nil {
			v.issue = err
		} else {
			v.edit(func(t *locales.Table) error { return t.Set(index, tag, v.form, decoded, locales.Ready) })
		}
	}
	if tag != v.table.Default {
		if exists && (tr.State != locales.Ready || e.Stale(tag, v.table.Default)) && widgets.Button(ui, i18n.Tr("editor.gameui.review", "Approve translation")) {
			v.edit(func(t *locales.Table) error { return t.Set(index, tag, v.form, text, locales.Ready) })
		}
		if !exists && widgets.Button(ui, i18n.Tr("editor.gameui.intentional_empty", "Leave intentionally blank")) {
			v.edit(func(t *locales.Table) error { return t.Set(index, tag, v.form, "", locales.Ready) })
		}
	}
	if _, done := widgets.TextFieldRect(ui, ui.ID("note"), widgets.Field(ui, i18n.Tr("editor.gameui.note", "Translator note")), &e.Note, false); done {
		v.edit(func(t *locales.Table) error { t.Entries[index].Note = e.Note; return nil })
	}
	refs := v.index.ByID[e.ID]
	widgets.LabelDim(ui, fmt.Sprintf("%s · %d", i18n.Tr("editor.gameui.references", "References"), len(refs)))
	for j, u := range refs {
		caption := u.Path + " · " + u.Field
		if u.Line > 0 {
			caption += fmt.Sprintf(" L%d", u.Line)
		}
		if widgets.ButtonRect(ui, ui.ID(fmt.Sprint(j)), ui.Cursor().Next(0), caption) {
			v.jump(u)
		}
	}
	for _, u := range v.index.Dynamic {
		widgets.LabelDim(ui, fmt.Sprintf("%s L%d · ?", u.Path, u.Line))
	}
	if widgets.Button(ui, i18n.Tr("editor.gameui.rename_key", "Rename and keep alias")) {
		v.ask(e.Key(), []string{i18n.Tr("editor.gameui.key", "Key")}, []string{e.Name}, func(t *locales.Table, a []string) error { return t.Rename(index, a[0]) })
	}
	for _, alias := range e.Aliases {
		widgets.LabelDim(ui, alias+" → "+e.Key())
	}
}

package projectsettings

import (
	"errors"
	"sort"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/engine/settings/settingsui"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	narrowPanel = 420
	ID          = "project_settings"
	CommandOpen = "file.project_settings"
)

type Deps struct {
	Manifest    *module.Manifest
	Tools       func(string) []workspace.Panel
	ShowTool    func(id string)
	Compare     func(before, after []byte)
	Project     *project.Project
	Sections    *module.Sections
	Settings    *es.Store
	Pages       func() []context.SettingsPage
	Pipeline    *pipeline.Pipeline
	Notices     services.Notices
	OnApply     func() string
	Reconfigure func() error
}

type Panel struct {
	d             Deps
	work          *project.Project
	saved         *history.History
	profiles      profileTools
	initial       state
	navScroll     float32
	navPage       string
	drafts        map[string]any
	proj          map[es.Key]schema.Value
	projDirty     bool
	tab           map[string]int
	filter        string
	layer, peer   string
	compareLayers bool
	scopeFilter   int
	ed            settingsui.Editor
	page          string
	dirty         bool
	err           string
	scroll        float32
	content       float32
	bar           widgets.ScrollState
	base          state
	undo          []state
	redo          []state
	gesture       bool
	touched       bool
	flash         string
	selectedKey   string
	hoverKey      string
	flashAt       float64
	flashGo       bool
}

func New(d Deps) *Panel {
	saved := history.New(nil)
	saved.SetLimit(64)
	return &Panel{d: d, saved: saved, drafts: map[string]any{}, tab: map[string]int{}}
}

func (p *Panel) ID() string {
	return ID
}

func (p *Panel) Title() string {
	if p.dirty {
		return i18n.Tr("editor.projectsettings.title", "Project Settings") + " *"
	}
	return i18n.Tr("editor.projectsettings.title", "Project Settings")
}

func (p *Panel) Show(page string) {
	if page != "" {
		p.page = page
		p.selectedKey, p.hoverKey = "", ""
		p.scroll = 0
	}
}

func (p *Panel) pages() []page {
	var out []page
	var custom []context.SettingsPage
	if p.d.Pages != nil {
		custom = p.d.Pages()
	}
	withSection := map[string]bool{}
	for _, sec := range p.d.Sections.List() {
		pg := page{id: sec.ID, group: sec.SettingsGroup, title: i18n.Lookup("docs.page.section/"+sec.ID, sec.Title), order: sec.Order, section: sec.ID, owner: sec.Owner}
		for _, sp := range custom {
			if sp.Section == sec.ID {
				pg.draw = sp.Draw
				pg.groupLabel = sp.GroupLabel
				if sp.Label.Key != "" || sp.Label.En != "" {
					pg.title = sp.Label.String()
				}
			}
		}
		if pg.draw == nil && sec.Type != nil {
			s := sec
			pg.drawUI = func(ui *core.Context, d any) bool { return auto(ui, s, d) }
		}
		if pg.draw != nil || pg.drawUI != nil {
			out = append(out, pg)
			withSection[sec.Owner] = true
		}
	}
	for _, o := range p.projectOwners() {
		if withSection[o.owner] {
			continue
		}
		owner := o.owner
		out = append(out, page{id: "defaults/" + owner, title: o.title, order: 500, owner: owner,
			settings: func(ui *core.Context) bool { return p.drawDefaults(ui, owner) }})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].order < out[j].order })
	return p.organize(out)
}

func (p *Panel) draft(id string) any {
	if d, ok := p.drafts[id]; ok {
		return d
	}
	if initial, ok := p.initial.drafts[id]; ok {
		d, err := p.d.Sections.Copy(id, initial)
		if err != nil {
			p.err = err.Error()
			return nil
		}
		p.drafts[id] = d
		return d
	}
	d, err := p.d.Sections.Draft(id)
	if err != nil {
		p.err = err.Error()
		return nil
	}
	original, err := p.d.Sections.Copy(id, d)
	if err != nil {
		p.err = err.Error()
		return nil
	}
	p.initial.drafts[id] = original
	p.drafts[id] = d
	return d
}

func (p *Panel) reset() {
	p.work = p.d.Project.Clone()
	p.drafts = map[string]any{}
	p.proj = map[es.Key]schema.Value{}
	if p.d.Settings != nil {
		p.proj = p.d.Settings.ProjectSource(p.work.Settings)
	}
	p.dirty, p.projDirty, p.err = false, false, ""
	p.undo, p.redo, p.gesture = nil, nil, false
	p.base = p.capture()
	p.initial = p.capture()
}

func (p *Panel) apply() {
	step, err := p.prepare()
	if err == nil {
		err = p.saved.ExecTransition(step)
	}
	p.finish(err)
}

func (p *Panel) finish(err error) {
	if err != nil {
		p.err = err.Error()
		if errors.Is(err, project.ErrChanged) {
			p.err = i18n.Tr("editor.projectsettings.stale", "The project changed. Review the current values and reload before applying.")
		}
		if p.d.Notices != nil {
			p.d.Notices.Notify(context.LevelError, p.err)
		}
		return
	}
	p.reset()
	msg := i18n.Tr("editor.projectsettings.saved_project_aego_settings_apply", "Saved project.aego, settings apply on the next Play")
	if p.d.OnApply != nil {
		if note := p.d.OnApply(); note != "" {
			msg = i18n.Tr("editor.projectsettings.saved_project_aego_note", "Saved project.aego, {note}", i18n.Str("note", note))
		}
	}
	if p.d.Notices != nil {
		p.d.Notices.Notify(context.LevelInfo, msg)
	}
}

func (p *Panel) Draw(f *services.Frame, r mathx.Rect) {
	p.hoverKey = ""
	ui := f.UI
	th := &ui.Theme
	if p.d.Project == nil {
		widgets.LabelDim(ui, i18n.Tr("editor.projectsettings.no_project", "No project"))
		return
	}
	if p.work == nil {
		p.reset()
	}
	pages := p.pages()
	nav := p.navigation(pages)
	if p.page == "" {
		p.page = pages[0].id
	}
	bar := ui.Cursor().Next(0)
	if widgets.ButtonRect(ui, ui.ID("apply"), mathx.Rect{X: bar.X, Y: bar.Y, W: 90, H: bar.H}, i18n.Tr("editor.projectsettings.apply", "Apply")) && p.dirty {
		p.apply()
	}
	if widgets.ButtonRect(ui, ui.ID("revert"), mathx.Rect{X: bar.X + 96, Y: bar.Y, W: 90, H: bar.H}, i18n.Tr("editor.projectsettings.revert", "Revert")) {
		p.reset()
	}
	status := mathx.Rect{X: bar.X + 196, Y: bar.Y, W: max(0, bar.W-196), H: bar.H}
	if p.d.Compare != nil && status.W >= bar.H {
		b := mathx.Rect{X: status.X, Y: status.Y, W: status.H, H: status.H}
		if widgets.IconButton(ui, ui.ID("compare"), b, "panel.diff", i18n.Tr("editor.projectsettings.review", "Review project.aego changes in Code")) {
			if err := p.review(); err != nil {
				p.err = err.Error()
			}
		}
		status.X += bar.H + 4
		status.W = max(0, status.W-bar.H-4)
	}
	switch {
	case p.err != "":
		ui.Text(widgets.Elide(ui, p.err, status.W), mathx.Vec2{X: status.X, Y: ui.TextY(status)}, th.Error)
	case p.dirty:
		ui.Text(widgets.Elide(ui, i18n.Tr("editor.projectsettings.unsaved_changes", "Unsaved changes"), status.W), mathx.Vec2{X: status.X, Y: ui.TextY(status)}, th.Warn)
	}
	top := bar.Y + bar.H + th.Spacing
	sw := th.ScrollbarW
	var body mathx.Rect
	if r.W < narrowPanel {
		sel := 0
		names := make([]string, len(nav))
		for i, pg := range nav {
			names[i] = pg.title
			if pg.id == p.page {
				sel = i
			}
		}
		row := mathx.Rect{X: r.X + th.Padding, Y: top, W: r.W - 2*th.Padding, H: th.RowHeight}
		if widgets.Combo(ui, ui.ID("pages"), row, &sel, names, false) && sel < len(nav) {
			p.Show(nav[sel].id)
		}
		top += th.RowHeight + th.Spacing
		body = mathx.Rect{X: r.X, Y: top, W: max(0, r.W-sw-2), H: max(0, r.Y+r.H-top)}
	} else {
		width := min(180, max(120, r.W*0.24))
		for _, pg := range nav {
			width = max(width, ui.TextSize(pg.title).X+42+sw)
		}
		left := mathx.Rect{X: r.X, Y: top, W: min(width, r.W*.32, 300), H: max(0, r.Y+r.H-top)}
		p.nav(ui, left, nav)
		body = mathx.Rect{X: left.X + left.W + 8, Y: top, W: max(0, r.X+r.W-left.X-left.W-8-sw-2), H: left.H}
	}
	view := body.H - th.Padding*2
	maxOff := max(0, p.content-view)
	if ui.MouseOver(ui.ID("scroll"), body) {
		if w := ui.ScrollY(th.RowHeight * 3); w != 0 {
			p.scroll -= w
		}
	}
	p.scroll = mathx.Clamp(p.scroll, 0, maxOff)
	ui.PushClip(body)
	ui.PushCursor(core.Cursor{X: body.X + th.Padding, Y: body.Y + th.Padding - p.scroll, W: body.W - 2*th.Padding, RowH: th.RowHeight, Pad: th.Padding, Space: th.Spacing})
	start := ui.Cursor().Y
	if p.flash != "" {
		if p.flashAt == 0 {
			p.flashAt = ui.Time
		}
		ui.Flash, ui.FlashAt, ui.FlashSeen = p.flash, p.flashAt, false
	}
	ui.PushID(p.page)
	changed := false
	for _, pg := range pages {
		if pg.id != p.page {
			continue
		}
		changed = p.drawPage(ui, pg)
		break
	}
	ui.PopID()
	if p.flash != "" {
		if ui.FlashSeen && p.flashGo {
			p.scroll = mathx.Clamp(ui.FlashY-start-view/3, 0, max(0, ui.Cursor().Y-start-view))
			p.flashGo = false
		}
		if ui.Time-p.flashAt > 2 {
			p.flash = ""
		}
		ui.Flash = ""
	}
	p.content = ui.Cursor().Y - start
	ui.PopCursor()
	ui.PopClip()
	track := mathx.Rect{X: body.X + body.W + 2, Y: body.Y, W: sw, H: body.H}
	widgets.ScrollBar(ui, ui.ID("vbar"), track, &p.scroll, p.content, view, &p.bar)
	if changed {
		p.touch()
	}
	p.settle(ui)
}

func (p *Panel) nav(ui *core.Context, r mathx.Rect, pages []page) {
	th := &ui.Theme
	ui.Rect(r, th.PanelAlt)
	r.Y += th.Padding
	r.H = max(0, r.H-2*th.Padding)
	rowH := th.RowHeight + 2
	if p.navPage != p.page {
		for i, pg := range pages {
			if pg.id == p.page {
				y := float32(i) * rowH
				p.navScroll = max(y+rowH-r.H, min(y, p.navScroll))
				break
			}
		}
		p.navPage = p.page
	}
	widgets.VirtualList(ui, ui.ID("sections"), r, len(pages), rowH, &p.navScroll, func(i int, row mathx.Rect) {
		pg := pages[i]
		row.X += 4
		row.W -= 8
		row.H = th.RowHeight
		id := ui.IDInt(1000 + i)
		if ui.Clicked(id, row) {
			p.Show(pg.id)
		}
		sel := pg.id == p.page
		col := th.TextDim
		switch {
		case sel:
			ui.RoundRect(row, th.Radius.Menu, th.SelectionDim)
			ui.Rect(mathx.Rect{X: row.X, Y: row.Y + 3, W: 2, H: row.H - 6}, th.Accent)
			col = th.Text
		case ui.Hot() == id:
			ui.RoundRect(row, th.Radius.Menu, th.WidgetHot)
			col = th.Text
		}
		if pg.icon != "" && widgets.HasIcon(ui, pg.icon) {
			widgets.IconAt(ui, mathx.Rect{X: row.X + 7, Y: row.Y + (row.H-16)/2, W: 16, H: 16}, pg.icon, col)
			row.X += 20
			row.W -= 20
		}
		ui.Text(widgets.Elide(ui, pg.title, row.W-14), mathx.Vec2{X: row.X + 10, Y: ui.TextY(row)}, col)
		if ui.TextSize(pg.title).X > row.W-14 {
			widgets.Tooltip(ui, id, pg.title)
		}
	})
}

func (p *Panel) drawPage(ui *core.Context, pg page) bool {
	if pg.settings != nil {
		return pg.settings(ui)
	}
	if pg.owner != "" && p.hasDefaults(pg.owner) && p.tabs(ui, pg.id) == 1 {
		return p.drawDefaults(ui, pg.owner)
	}
	switch {
	case pg.project != nil:
		return pg.project(ui, p.work)
	case pg.draw != nil:
		if d := p.draft(pg.section); d != nil {
			return pg.draw(d)
		}
	case pg.drawUI != nil:
		if d := p.draft(pg.section); d != nil {
			return pg.drawUI(ui, d)
		}
	}
	return false
}

func (p *Panel) Focus(page, field string) {
	p.Show(page)
	if page == "registry" {
		p.scopeFilter = 0
		p.filter = ""
	}
	p.flash, p.flashAt, p.flashGo = field, 0, true
}

// Refresh reloads the panel after project.aego changed outside it, unless the user has unapplied changes.
func (p *Panel) Refresh() {
	if p.work == nil {
		return
	}
	if p.dirty {
		p.d.Notices.Notify(context.LevelWarn, i18n.Note("editor.projectsettings.project_aego_changed_while_project", "Project settings changed elsewhere. Review your draft before reverting to the current version."))
		return
	}
	p.reset()
}

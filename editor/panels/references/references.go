package references

import (
	"path"
	"sort"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/refs"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/tasks"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	ID          = "references"
	MissingID   = "missing_references"
	CommandFind = "assets.find_references"
)

type Deps struct {
	BuildInfo       func(ids.AssetID) string
	ShowExportAsset func(ids.AssetID)
	Refs            *refs.Service
	Pipeline        *pipeline.Pipeline
	Docs            services.Documents
	Selection       services.Selection
	Nav             services.Navigation
	Notices         services.Notices
	Tasks           *tasks.Queue
	Delete          func([]ids.AssetID)
	Show            func(id ids.AssetID)
	ShowHierarchy   func()
}

func kindIcon(k asset.ArtifactKind, project bool) string {
	switch {
	case project:
		return "cat.settings"
	case k == asset.ArtScript:
		return "file.script"
	case k == asset.ArtScene:
		return "file.scene"
	case k == asset.ArtPrefab:
		return "file.prefab"
	case k == asset.ArtData:
		return "file.data"
	case k == asset.ArtTable:
		return "file.table"
	case k == asset.ArtPreset:
		return "file.preset"
	}
	return "file.unknown"
}

func openPlace(d Deps, r refs.Ref, pl refs.Place) {
	switch {
	case r.Project:
		d.Notices.Notify(context.LevelInfo, i18n.Note("editor.references.the_startup_scene_is_set", "The startup scene is set in Project Settings"))
	case r.Kind == asset.ArtScene || r.Kind == asset.ArtPrefab:
		if _, err := d.Docs.Documents().Open(r.Path); err != nil {
			d.Notices.Notify(context.LevelError, err.Error())
			return
		}
		if !pl.Node.IsZero() {
			d.Selection.Select(pl.Node)
			if d.ShowHierarchy != nil {
				d.ShowHierarchy()
			}
		}
	case pl.Pos.Line > 0:
		d.Nav.Open(context.SourceFieldAt(r.Path, pl.Pos.Line, pl.Pos.Col))
	default:
		d.Nav.Open(context.Location{Path: r.Path, Offset: -1})
	}
}

func pickAsset(ui *core.Context, pid core.ID, pl *pipeline.Pipeline, kind asset.ArtifactKind, q *string, skip ids.AssetID) (ids.AssetID, bool) {
	if !ui.BeginPopup(pid, 360) {
		return ids.AssetID{}, false
	}
	widgets.SearchField(ui, core.IDSeq(pid, 1), ui.Cursor().Next(0), q)
	needle := strings.ToLower(strings.TrimSpace(*q))
	list := pl.Assets()
	sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
	var got ids.AssetID
	picked, n := false, 0
	for _, a := range list {
		if n >= 200 {
			break
		}
		if a.ID == skip || (kind != "" && a.Kind != kind) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(a.Path), needle) && !strings.Contains(a.ID.String(), needle) {
			continue
		}
		n++
		if widgets.Selectable(ui, core.IDSeq(pid, 10+n), a.Path, false) {
			got, picked = a.ID, true
			ui.ClosePopup(pid)
		}
	}
	if n == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.references.no_matching_assets", "No matching assets"))
	}
	ui.EndPopup()
	return got, picked
}

func runReplace(d Deps, from, to ids.AssetID, label string, done func()) {
	job, err := d.Refs.Begin(from, to)
	if err != nil {
		d.Notices.Notify(context.LevelError, err.Error())
		return
	}
	applyReplacement(d, job, label, done)
}

func applyReplacement(d Deps, job *refs.Job, label string, done func()) {
	finish := func(err error) {
		if err == nil {
			err = d.Refs.Finish(job)
		}
		switch {
		case err != nil:
			d.Notices.Notify(context.LevelError, err.Error())
		default:
			n := len(job.Changed()) + len(job.Docs)
			msg := i18n.Tr("editor.references.label_n_file_s_updated", "{label}: {n} file(s) updated", i18n.Str("label", label), i18n.Str("n", strconv.Itoa(n)))
			if len(job.Changed()) > 0 {
				msg += i18n.Tr("editor.references.originals_in_backup", ", originals in {backup}", i18n.Str("backup", job.Backup))
			}
			d.Notices.Notify(context.LevelInfo, msg)
		}
		if done != nil {
			done()
		}
	}
	if len(job.Files) == 0 {
		finish(job.Rewrite())
		return
	}
	if d.Tasks == nil {
		finish(job.Rewrite())
		return
	}
	d.Tasks.Work(tasks.Spec{Title: label, Kind: "refs", Detail: strings.Join(job.Files, ", ")}, func(*tasks.Task) error {
		return job.Rewrite()
	}).Then(func(t *tasks.Task) {
		if t.State() == tasks.Canceled {
			if done != nil {
				done()
			}
			return
		}
		finish(t.Err())
	})
}

type row struct {
	hit   int
	place int
}

type navigation struct {
	target   ids.AssetID
	outgoing bool
	filter   string
	scroll   float32
}

type Panel struct {
	navigation
	version  uint64
	issue    error
	back     []navigation
	follow   ids.AssetID
	d        Deps
	kind     asset.ArtifactKind
	hits     []refs.Hit
	lookup   *tasks.Task
	rows     []row
	deleting []ids.AssetID
	pick     string
}

func New(d Deps) *Panel {
	return &Panel{d: d}
}

func (p *Panel) ID() string {
	return ID
}

func (p *Panel) Title() string {
	return i18n.Tr("editor.references.title", "References")
}

func (p *Panel) Icon() string {
	return "panel.references"
}

func (p *Panel) Target() ids.AssetID { return p.target }

func (p *Panel) BuildInfo() string {
	if p.d.BuildInfo == nil || p.target.IsZero() {
		return ""
	}
	return p.d.BuildInfo(p.target)
}

func (p *Panel) ShowDependencies(id ids.AssetID) {
	p.ShowMatchingDependencies(id, "")
}

func (p *Panel) ShowMatchingDependencies(id ids.AssetID, filter string) {
	p.back = nil
	p.load(navigation{target: id, outgoing: true, filter: filter}, nil)
}

func (p *Panel) Show(id ids.AssetID, deleting []ids.AssetID) {
	if p.target == id && !id.IsZero() && len(deleting) == 0 && len(p.deleting) == 0 {
		if p.version == 0 || p.version != p.d.Refs.Refresh() || p.issue != nil {
			p.refresh()
		}
		return
	}
	p.back = nil
	p.load(navigation{target: id}, deleting)
}

func (p *Panel) load(view navigation, deleting []ids.AssetID) {
	p.navigation = view
	id := view.target
	p.deleting = deleting
	p.follow = ids.AssetID{}
	p.kind = ""
	if e, ok := p.d.Pipeline.Entry(id); ok {
		p.kind = e.Kind
	} else if g, ok := p.d.Pipeline.Grave(id); ok {
		p.kind = g.Kind
	}
	p.refresh()
}

func (p *Panel) refresh() {
	p.cancelLookup()
	p.issue = nil
	p.version = p.d.Refs.Refresh()
	if p.outgoing {
		p.hits, p.issue = p.d.Refs.Requires(p.target)
	} else {
		if p.d.Tasks == nil {
			p.hits = p.d.Refs.Find(p.target)
		} else {
			p.hits = p.d.Refs.Incoming(p.target)
			p.resolveNext(0)
		}
	}
	p.filterRows()
}

func (p *Panel) filterRows() {
	needle := strings.ToLower(strings.TrimSpace(p.filter))
	match := func(text string) bool { return strings.Contains(strings.ToLower(text), needle) }
	p.rows = p.rows[:0]
	for i, h := range p.hits {
		show := needle == "" || match(h.Ref.Path) || match(h.Ref.Asset.String()) || match(string(h.Ref.Kind))
		header := show
		if show {
			p.rows = append(p.rows, row{hit: i, place: -1})
		}
		for j := range h.Places {
			if !show && !match(h.Places[j].String()) {
				continue
			}
			if !header {
				p.rows = append(p.rows, row{hit: i, place: -1})
				header = true
			}
			p.rows = append(p.rows, row{hit: i, place: j})
		}
	}
}

func (p *Panel) name() string {
	if rel, ok := p.d.Pipeline.PathOf(p.target); ok {
		return rel
	}
	if g, ok := p.d.Pipeline.Grave(p.target); ok {
		return i18n.Tr("editor.references.path_deleted", "{path} (deleted)", i18n.Str("path", g.Path))
	}
	return p.target.String()
}

func (p *Panel) Draw(f *services.Frame, r mathx.Rect) {
	ui := f.UI
	th := &ui.Theme
	if p.target.IsZero() {
		widgets.LabelWrapped(ui, i18n.Tr("editor.references.select_asset_hint", "Select an asset and press {key} or use Find References in its menu.", i18n.Str("key", "Shift+F12")), true)
		return
	}
	if p.d.Refs.Refresh() != p.version {
		p.refresh()
	}
	head := ui.Cursor().Next(0)
	if n := len(p.back); n != 0 {
		if widgets.IconButton(ui, ui.ID("back"), mathx.Rect{X: head.X, Y: head.Y, W: head.H, H: head.H}, "nav.back", i18n.Tr("editor.references.previous", "Previous asset")) {
			p.previous()
		}
		head.X += head.H + 4
		head.W -= head.H + 4
	}
	rw := ui.TextSize(i18n.Tr("editor.references.refresh", "Refresh")).X + 16
	ui.PushClip(mathx.Rect{X: head.X, Y: head.Y, W: head.W - rw - 4, H: head.H})
	ui.Text(path.Base(p.name()), mathx.Vec2{X: head.X, Y: ui.TextY(head)}, th.Text)
	ui.Text(path.Dir(p.name()), mathx.Vec2{X: head.X + ui.TextSize(path.Base(p.name())).X + 10, Y: ui.TextY(head)}, th.TextDim)
	ui.PopClip()
	if widgets.ButtonRect(ui, ui.ID("refresh"), mathx.Rect{X: head.X + head.W - rw, Y: head.Y, W: rw, H: head.H}, i18n.Tr("editor.references.refresh", "Refresh")) {
		p.refresh()
	}
	widgets.LabelDim(ui, p.target.String())
	if hint := p.BuildInfo(); hint != "" && p.d.ShowExportAsset != nil {
		row := ui.Cursor().Next(0)
		id := ui.ID("asset-report")
		if ui.Clicked(id, row) {
			p.d.ShowExportAsset(p.target)
		}
		if ui.Hot() == id {
			ui.Rect(row, th.Selection)
		}
		widgets.IconAt(ui, mathx.Rect{X: row.X, Y: row.Y + (row.H-16)/2, W: 16, H: 16}, "file.package", th.TextDim)
		row.X, row.W = row.X+20, max(0, row.W-20)
		line, _, _ := strings.Cut(hint, "\n")
		ui.PushClip(row)
		ui.TextIn(row, line, th.Text, core.AlignLeft)
		ui.PopClip()
		widgets.Tooltip(ui, id, hint)
	}
	p.tabs(ui)
	search := ui.Cursor().Next(0)
	if widgets.SearchField(ui, ui.ID("filter"), search, &p.filter) {
		p.filterRows()
		p.scroll = 0
	}
	switch {
	case p.issue != nil:
		widgets.LabelWrapped(ui, p.issue.Error(), true)
	case p.lookup != nil:
		widgets.LabelDim(ui, p.lookup.Title)
	case len(p.hits) == 0 && p.outgoing:
		widgets.LabelDim(ui, i18n.Tr("editor.references.no_dependencies", "No static dependencies found"))
	case len(p.hits) == 0:
		widgets.LabelDim(ui, i18n.Tr("editor.references.nothing_references_this_asset", "No static references found"))
	case len(p.rows) == 0:
		widgets.LabelDim(ui, i18n.Tr("editor.references.no_matching_assets", "No matching assets"))
	}
	foot := float32(0)
	if !p.outgoing {
		foot = th.RowHeight + th.Padding
	}
	top := ui.Cursor().Y
	list := mathx.Rect{X: r.X, Y: top, W: r.W, H: max(0, r.Y+r.H-top-foot)}
	widgets.VirtualList(ui, ui.ID("rows"), list, len(p.rows), th.RowHeight, &p.scroll, func(i int, rr mathx.Rect) {
		p.drawRow(ui, i, rr)
	})
	ui.Cursor().Y = list.Y + list.H + 4
	if !p.outgoing {
		p.footer(ui)
	}
	if !p.follow.IsZero() {
		p.inspect(p.follow)
	}
}

func (p *Panel) previous() {
	if n := len(p.back); n > 0 {
		prev := p.back[n-1]
		p.back = p.back[:n-1]
		p.load(prev, nil)
	}
}

func (p *Panel) ancestor(target ids.AssetID) int {
	for i := len(p.back) - 1; i >= 0; i-- {
		if p.back[i].target == target && p.back[i].outgoing == p.outgoing {
			return i
		}
	}
	return -1
}

func (p *Panel) inspect(target ids.AssetID) {
	if i := p.ancestor(target); i >= 0 {
		prev := p.back[i]
		p.back = p.back[:i]
		p.load(prev, nil)
		return
	}
	p.back = append(p.back, p.navigation)
	if len(p.back) > 64 {
		p.back = p.back[1:]
	}
	p.load(navigation{target: target, outgoing: p.outgoing}, nil)
}

func (p *Panel) drawRow(ui *core.Context, i int, rr mathx.Rect) {
	th := &ui.Theme
	rw := p.rows[i]
	h := &p.hits[rw.hit]
	id := core.IDSeq(ui.ID("row"), i)
	if rw.place < 0 && !h.Ref.Asset.IsZero() && len(p.deleting) == 0 && h.Ref.Asset != p.target {
		rr.W = max(0, rr.W-rr.H)
		if widgets.IconButton(ui, core.IDSeq(id, 1), mathx.Rect{X: rr.X + rr.W, Y: rr.Y, W: rr.H, H: rr.H}, "nav.forward", i18n.Tr("editor.references.follow", "Inspect this asset’s references")) {
			p.follow = h.Ref.Asset
		}
	}
	if ui.Clicked(id, rr) {
		pl := refs.Place{}
		if rw.place >= 0 {
			pl = h.Places[rw.place]
		}
		source := h.Ref
		if p.outgoing && rw.place >= 0 {
			source = p.d.Refs.Source(p.target)
		}
		if len(h.Scripts) > 0 && (!p.outgoing || rw.place >= 0) {
			a := h.Scripts[max(0, rw.place)]
			p.d.Nav.Open(context.AtOffset(a.File, a.Offset))
		} else {
			openPlace(p.d, source, pl)
		}
	}
	if ui.Hot() == id {
		ui.Rect(rr, th.WidgetHot)
	}
	ui.PushClip(rr)
	if rw.place < 0 {
		widgets.IconAt(ui, mathx.Rect{X: rr.X + 2, Y: rr.Y + (rr.H-16)/2, W: 16, H: 16}, kindIcon(h.Ref.Kind, h.Ref.Project), th.TextDim)
		text := h.Ref.Path
		if p.ancestor(h.Ref.Asset) >= 0 {
			text = i18n.Tr("editor.references.cycle", "Cycle · back to {path}", i18n.Str("path", text))
		}
		if h.Dirty {
			text += "  *"
		} else if h.Open {
			text += "  " + i18n.Tr("editor.references.open_doc", "(open)")
		}
		widgets.Tooltip(ui, id, text+"  "+h.Ref.Asset.String())
		ui.Text(text, mathx.Vec2{X: rr.X + 24, Y: ui.TextY(rr)}, th.Text)
		if h.Err != nil {
			ui.TextIn(rr, h.Err.Error(), th.Error, core.AlignRight)
		}
	} else {
		text, tip := placeLabel(h.Places[rw.place])
		if len(h.Scripts) > 0 && h.Scripts[rw.place].Folder {
			text = i18n.Tr("editor.references.possible", "Possible match in folder") + " · " + text
		}
		ui.Text(text, mathx.Vec2{X: rr.X + 24 + th.Indent, Y: ui.TextY(rr)}, th.TextDim)
		widgets.Tooltip(ui, id, tip+"  "+h.Places[rw.place].String())
	}
	ui.PopClip()
}

func (p *Panel) footer(ui *core.Context) {
	row := ui.Cursor().Next(0)
	x := row.X
	btn := func(id, label string, enabled bool) (bool, mathx.Rect) {
		w := ui.TextSize(label).X + 18
		r := mathx.Rect{X: x, Y: row.Y, W: w, H: row.H}
		x += w + 6
		if !enabled {
			ui.TextIn(r, label, ui.Theme.TextDisabled, core.AlignCenter)
			return false, r
		}
		return widgets.ButtonRect(ui, ui.ID(id), r, label), r
	}
	has := len(p.hits) > 0 && p.filter == "" && p.lookup == nil && p.issue == nil
	pid := ui.ID("pick")
	if ok, r := btn("replace", i18n.Tr("editor.references.replace_with", "Replace with…"), has); ok {
		p.pick = ""
		ui.CloseAllPopups()
		ui.OpenPopup(pid, mathx.Vec2{X: r.X, Y: r.Y - 300})
	}
	if ok, _ := btn("clear", i18n.Tr("editor.references.clear_references_button", "Clear References"), has); ok {
		do, ok := p.prepare(ids.AssetID{})
		if !ok {
			return
		}
		p.d.Notices.Ask(context.Question{
			Title:   i18n.Tr("editor.references.clear_references", "Clear references"),
			Message: i18n.Tr("editor.references.every_reference_to_name_becomes", "Every reference to {name} becomes None. Files that are not open are rewritten on disk; their originals go to .aego/recovery.", i18n.Str("name", p.name())),
			Buttons: []string{i18n.Tr("editor.references.clear", "Clear"), i18n.Tr("editor.references.cancel", "Cancel")},
			Then: func(c int) {
				if c == 0 {
					do(i18n.Tr("editor.history.clear_references_to", "Clear references to {name}", i18n.Str("name", path.Base(p.name()))))
				}
			},
		})
	}
	if len(p.deleting) > 0 && p.d.Delete != nil {
		label := i18n.Tr("editor.references.delete_deleting_asset_s", "Delete {deleting} asset(s)", i18n.Str("deleting", strconv.Itoa(len(p.deleting))))
		if ok, _ := btn("delete", label, p.lookup == nil && p.issue == nil); ok {
			list := p.deleting
			p.deleting = nil
			p.d.Delete(list)
			p.refresh()
		}
	}
	if to, ok := pickAsset(ui, pid, p.d.Pipeline, p.kind, &p.pick, p.target); ok {
		do, ok := p.prepare(to)
		if !ok {
			return
		}
		rel, _ := p.d.Pipeline.PathOf(to)
		p.d.Notices.Ask(context.Question{
			Title:   i18n.Tr("editor.references.replace_references", "Replace references"),
			Message: i18n.Tr("editor.references.replace_every_reference_to_name", "Replace every reference to {name} with {rel}. Files that are not open are rewritten on disk; their originals go to .aego/recovery.", i18n.Str("name", p.name()), i18n.Str("rel", rel)),
			Buttons: []string{i18n.Tr("editor.references.replace", "Replace"), i18n.Tr("editor.references.cancel", "Cancel")},
			Then: func(c int) {
				if c == 0 {
					do(i18n.Tr("editor.history.replace_references_to", "Replace references to {name}", i18n.Str("name", path.Base(p.name()))))
				}
			},
		})
	}
}

// placeLabel names the node by its last path segment and keeps the path for the tooltip.
func placeLabel(pl refs.Place) (text, tip string) {
	p := strings.TrimPrefix(pl.Path, "/")
	short := pl
	short.Path = path.Base(p)
	if p == "" {
		short.Path = ""
	}
	return short.String(), p
}

func (p *Panel) tabs(ui *core.Context) {
	r := ui.Cursor().Next(0)
	r.W = max(0, (r.W-4)/2)
	for i, label := range []string{i18n.Tr("editor.references.incoming", "Used by"), i18n.Tr("editor.references.outgoing", "Dependencies")} {
		on := (i == 1) == p.outgoing
		if on {
			label += " (" + strconv.Itoa(len(p.hits)) + ")"
		}
		if widgets.ToggleButton(ui, core.IDSeq(ui.ID("direction"), i), r, label, &on) && on {
			p.outgoing = i == 1
			p.scroll = 0
			p.refresh()
		}
		r.X += r.W + 4
	}
}

func (p *Panel) prepare(to ids.AssetID) (func(string), bool) {
	j, err := p.d.Refs.Begin(p.target, to)
	if err == nil {
		_, err = j.Preview()
	}
	if err != nil {
		p.d.Notices.Notify(context.LevelError, err.Error())
		return nil, false
	}
	return func(label string) { applyReplacement(p.d, j, label, p.refresh) }, true
}

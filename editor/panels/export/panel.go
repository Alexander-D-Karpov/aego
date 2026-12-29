package export

import (
	"path/filepath"
	"strconv"
	"sync/atomic"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/editor/core/tasks"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/project"
	uicore "go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	ID          = "export"
	Release     = project.BuildRelease
	Development = project.BuildDevelopment
	Debug       = project.BuildDebug
)

func availableProfiles(x services.Exporter) []string {
	if source, ok := x.(services.ExportProfiles); ok {
		return source.Profiles()
	}
	return []string{Development, Release}
}

type Deps struct {
	Scenes         func() map[ids.AssetID]string
	Project        *project.Project
	Ask            func(context.Question)
	Nav            services.Navigation
	ShowReferences func(ids.AssetID)
	Review         func(ready func(useSaved map[string]bool))
	Exporter       services.Exporter
	Tasks          *tasks.Queue
	PickFolder     func(start string, done func(string))
}

type runner interface {
	Run(out, target string) error
}

type line struct {
	icon  string
	col   mathx.Color
	text  string
	right string
}

type Panel struct {
	application                              project.BuildApplication
	selected                                 project.BuildPreset
	recent                                   []state.BuildResult
	presets                                  *history.History
	presetScroll                             float32
	arch                                     string
	startMuted, stored, split, singlePackage bool
	trimPrefabs                              bool
	prefabFolders                            string
	limit                                    int64

	d                                      Deps
	target                                 string
	profile                                string
	out                                    string
	running                                *tasks.Task
	stage                                  atomic.Value
	rep                                    *services.ExportReport
	last                                   *services.ExportReport
	changes                                []services.ExportAsset
	comparing, available                   bool
	builtTarget, builtProfile, builtPreset string
	issues                                 []problems.Diagnostic
	msg                                    string
	scroll                                 float32
	selectedAsset                          ids.AssetID
	selectedBounds                         mathx.Rect
	assetRows                              map[ids.AssetID]int
	reveal                                 bool
	shown                                  string
	shownOf                                string
	shownW                                 float32
}

func New(d Deps) *Panel {
	h := history.New(nil)
	h.SetLimit(32)
	return &Panel{d: d, target: "host", profile: Development, presets: h}
}

func (p *Panel) ID() string {
	return ID
}

func (p *Panel) Title() string {
	return i18n.Tr("editor.export.title", "Export")
}

func (p *Panel) Icon() string {
	return "file.package"
}

func errorCount(ds []problems.Diagnostic) (int, int) {
	e, w := 0, 0
	for _, d := range ds {
		switch d.Severity {
		case problems.Error:
			e++
		case problems.Warning:
			w++
		}
	}
	return e, w
}

func (p *Panel) check() {
	x := p.d.Exporter
	prep, req := x.Prepare(), p.request(p.output())
	req.CheckOnly = true
	var rep services.ExportReport
	var problem error
	p.stage.Store("checking")
	p.running = p.d.Tasks.Work(tasks.Spec{Title: i18n.Tr("editor.export.check_export_prof", "Check export ({prof})", i18n.Str("prof", req.Profile)), Kind: "export"}, func(t *tasks.Task) error {
		req.Context = t.Context()
		rep, problem = x.Export(prep, req, nil)
		return problem
	}).Then(func(t *tasks.Task) {
		p.running = nil
		if t.State() == tasks.Canceled {
			p.msg = i18n.Tr("editor.export.check_canceled", "Check canceled")
			return
		}
		p.scroll = 0
		p.clearFocus()
		p.rep, p.issues = nil, rep.Issues
		if (req.TrimPrefabs && problem == nil) || project.CheckOnlyProfile(req.Profile) {
			p.rep = &rep
		}
		p.comparing, p.available = false, false
		e, w := errorCount(rep.Issues)
		switch {
		case e > 0:
			p.msg = i18n.TrN("editor.export.blocked", int64(e), "Export is blocked by {n} problem", "Export is blocked by {n} problems")
		case problem != nil:
			p.msg = problem.Error()
		case project.CheckOnlyProfile(req.Profile):
			p.msg = i18n.Tr("editor.export.check_only", "Check complete. This profile does not build an application.")
		case w > 0:
			p.msg = i18n.Tr("editor.export.ready_warnings", "Ready to export, {warnings}", i18n.Str("warnings", i18n.TrN("editor.export.warnings", int64(w), "{n} warning", "{n} warnings")))
		default:
			p.msg = i18n.Tr("editor.export.ready", "Ready to export")
		}
	})
}

func (p *Panel) export(out string) {
	req := p.request(out)
	ready := func(paths map[string]bool) {
		if p.running == nil && p.request(p.output()) == req {
			p.startExport(req, paths)
		}
	}
	if p.d.Review != nil {
		p.d.Review(ready)
	} else {
		ready(nil)
	}
}
func (p *Panel) startExport(req services.ExportRequest, paths map[string]bool) {
	x := p.d.Exporter
	var prep any
	if saved, ok := x.(interface{ PrepareSaved(map[string]bool) any }); ok && len(paths) > 0 {
		prep = saved.PrepareSaved(paths)
	} else {
		prep = x.Prepare()
	}
	out := req.Out
	config := p.current()
	var rep services.ExportReport
	var err error
	p.stage.Store("starting")
	p.running = p.d.Tasks.Work(tasks.Spec{Title: i18n.Tr("editor.export.export_target_profile", "Export {target} {profile}", i18n.Str("target", req.Target), i18n.Str("profile", req.Profile)), Kind: "export", Detail: out}, func(t *tasks.Task) error {
		req.Context = t.Context()
		rep, err = x.Export(prep, req, func(f float32, s string) {
			t.SetProgress(f)
			p.stage.Store(s)
		})
		return err
	}).Then(func(t *tasks.Task) {
		p.running = nil
		if t.State() == tasks.Canceled && !rep.Published {
			p.msg = i18n.Tr("editor.export.canceled", "Export canceled")
			return
		}
		p.scroll = 0
		p.clearFocus()
		p.rep, p.issues = &rep, rep.Issues
		p.changes, p.comparing, p.available = nil, false, false
		if rep.Published {
			p.remember(config)
			p.builtTarget, p.builtProfile, p.builtPreset = req.Target, req.Profile, ""
			if req.PresetID != "" && req.PresetID == config.Build.ID {
				p.builtPreset = config.Build.Name
			}
			if rep.Compare != nil && p.last != nil {
				var problem error
				p.changes, problem = rep.Compare(p.last)
				p.available = problem == nil
			}
			p.last = &rep
		}
		switch {
		case rep.Blocked:
			e, _ := errorCount(rep.Issues)
			p.msg = i18n.TrN("editor.export.blocked", int64(e), "Export is blocked by {n} problem", "Export is blocked by {n} problems")
		case err != nil:
			p.msg = i18n.Tr("editor.export.failed", "Export failed: {err}", i18n.Str("err", err.Error()))
		default:
			p.msg = i18n.Tr("editor.export.exported_to", "Exported to {dir}", i18n.Str("dir", filepath.Base(rep.Out)))
		}
	})
}

func (p *Panel) lines(ui *uicore.Context) []line {
	th := &ui.Theme
	var out []line
	for _, d := range p.issues {
		l := line{icon: "log.info", col: th.TextDim, text: d.Message, right: d.Code}
		switch d.Severity {
		case problems.Error:
			l.icon, l.col = "log.error", th.Error
		case problems.Warning:
			l.icon, l.col = "status.warning", th.Warn
		}
		if d.Subject.File != "" {
			l.text = d.Subject.File
			if d.Subject.Line > 0 {
				l.text += ":" + strconv.Itoa(d.Subject.Line)
			}
			l.text += ": " + d.Message
		}
		out = append(out, l)
	}
	if p.rep != nil && (!p.rep.Blocked || project.CheckOnlyProfile(p.profile)) {
		for _, kv := range p.rep.Lines {
			out = append(out, line{text: kv[0], right: kv[1], col: th.Text})
		}
	}
	return out
}

func (p *Panel) output() string {
	def := p.d.Exporter.Out(p.buildTarget(), p.profile)
	if p.out == "" {
		return def
	}
	return filepath.Join(p.out, filepath.Base(def))
}

func (p *Panel) Draw(f *services.Frame, r mathx.Rect) {
	ui := f.UI
	th := &ui.Theme
	pad := th.Padding
	wide := r.W >= 760
	left := mathx.Rect{X: r.X + pad, Y: r.Y + pad, W: r.W - 2*pad, H: r.H - 2*pad}
	right := left
	if wide {
		left.W = min(560, r.W*0.55)
		right = mathx.Rect{X: left.X + left.W + 2*pad, Y: left.Y, W: r.X + r.W - pad - (left.X + left.W + 2*pad), H: left.H}
		ui.Rect(mathx.Rect{X: left.X + left.W + pad, Y: r.Y + pad, W: 1, H: r.H - 2*pad}, th.Separator)
	}
	ui.PushCursor(uicore.Cursor{X: left.X, Y: left.Y, W: left.W, RowH: th.RowHeight, Pad: pad, Space: 6})
	p.settings(ui)
	end := ui.Cursor().Y
	ui.PopCursor()
	if !wide {
		right = mathx.Rect{X: left.X, Y: end + pad, W: left.W, H: max(0, r.Y+r.H-end-2*pad)}
	}
	p.results(ui, right)
}

func targetNames() map[string]string {
	return map[string]string{"host": i18n.Tr("editor.export.target.host", "This computer"), "linux": "Linux", "windows": "Windows", "darwin": "macOS", "web": i18n.Tr("editor.export.target.web", "Web")}
}

func profileNote(p string) string {
	switch p {
	case project.BuildServer:
		return i18n.Tr("editor.export.profile.server.note", "Check headless dependencies only.")
	case project.BuildMobile:
		return i18n.Tr("editor.export.profile.mobile.note", "Check resources and touch input only.")
	case Debug:
		return i18n.Tr("editor.export.profile.debug.note", "Script steps and local diagnostics.")
	case Development:
		return i18n.Tr("editor.export.profile.development.note", "Logs and runtime checks on, faster to build.")
	case Release:
		return i18n.Tr("editor.export.profile.release.note", "Optimized and stripped, for players.")
	}
	return ""
}

const labelW = 96

func profileNames() map[string]string {
	return map[string]string{
		project.BuildServer: i18n.Tr("editor.export.profile.server", "Server"),
		project.BuildMobile: i18n.Tr("editor.export.profile.mobile", "Mobile"),
		Debug:               i18n.Tr("editor.export.profile.debug", "Debug"),
		Development:         i18n.Tr("editor.export.profile.development", "Development"),
		Release:             i18n.Tr("editor.export.profile.release", "Release"),
	}
}

// field reserves a row with a label on the left and returns the rest of it.
func field(ui *uicore.Context, text string) mathx.Rect {
	th := &ui.Theme
	row := ui.Cursor().Next(th.RowHeight + 4)
	ui.Text(text, mathx.Vec2{X: row.X, Y: ui.TextY(row)}, th.TextDim)
	return mathx.Rect{X: row.X + labelW, Y: row.Y, W: max(0, row.W-labelW), H: row.H}
}

// segments draws one choice as a joined row of buttons; the chosen one is filled.
func (p *Panel) segments(ui *uicore.Context, row mathx.Rect, key string, opts []string, names map[string]string, cur *string) float32 {
	th := &ui.Theme
	var total float32
	for _, o := range opts {
		total += ui.TextSize(label(names, o)).X + 24
	}
	if total > row.W {
		namesList := make([]string, len(opts))
		index := 0
		for i, o := range opts {
			namesList[i] = label(names, o)
			if *cur == o {
				index = i
			}
		}
		if widgets.Combo(ui, ui.ID(key), row, &index, namesList, false) && p.running == nil {
			*cur = opts[index]
		}
		return row.W
	}
	x := row.X
	ui.Box(mathx.Rect{X: row.X, Y: row.Y, W: min(total, row.W), H: row.H}, th.Radius.Button, th.Widget, th.Border)
	for i, o := range opts {
		name := label(names, o)
		w := ui.TextSize(name).X + 24
		rr := mathx.Rect{X: x, Y: row.Y, W: w, H: row.H}
		id := uicore.IDSeq(ui.ID(key), i)
		hit := ui.Clicked(id, rr)
		switch {
		case *cur == o:
			ui.RoundRect(mathx.Rect{X: rr.X + 2, Y: rr.Y + 2, W: rr.W - 4, H: rr.H - 4}, th.Radius.Button, th.Accent)
		case ui.Hot() == id && p.running == nil:
			ui.RoundRect(mathx.Rect{X: rr.X + 2, Y: rr.Y + 2, W: rr.W - 4, H: rr.H - 4}, th.Radius.Button, th.WidgetHot)
		}
		col := th.Text
		if *cur == o {
			col = th.Background
		}
		ui.PushClip(rr)
		ui.TextIn(rr, name, col, uicore.AlignCenter)
		ui.PopClip()
		if hit && p.running == nil {
			*cur = o
		}
		x += w
	}
	return x - row.X
}

func label(names map[string]string, o string) string {
	if n, ok := names[o]; ok {
		return n
	}
	return o
}

// action is a button with an icon; primary ones are filled with the accent.
func (p *Panel) action(ui *uicore.Context, key string, x *float32, y, h float32, icon, text string, on, primary bool) bool {
	th := &ui.Theme
	w := ui.TextSize(text).X + 40
	r := mathx.Rect{X: *x, Y: y, W: w, H: h}
	*x += w + 6
	id := ui.ID(key)
	hit := on && ui.Clicked(id, r)
	bg, fg, border := th.Widget, th.Text, th.Border
	switch {
	case !on:
		bg, fg = th.Panel, th.TextDisabled
	case primary:
		bg, fg, border = th.Accent, th.Background, th.Accent
		if ui.Hot() == id {
			bg = th.AccentDim
		}
	case ui.Hot() == id:
		bg = th.WidgetHot
	}
	ui.Box(r, th.Radius.Button, bg, border)
	widgets.IconAt(ui, mathx.Rect{X: r.X + 10, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, icon, fg)
	ui.Text(text, mathx.Vec2{X: r.X + 30, Y: ui.TextY(r)}, fg)
	return hit
}

func (p *Panel) settings(ui *uicore.Context) {
	th := &ui.Theme
	x := p.d.Exporter
	p.presetRow(ui)
	before := p.current()
	p.segments(ui, field(ui, i18n.Tr("editor.export.target", "Target")), "target", x.Targets(), targetNames(), &p.target)
	prof := field(ui, i18n.Tr("editor.export.profile", "Profile"))
	w := p.segments(ui, prof, "profile", availableProfiles(x), profileNames(), &p.profile)
	note := mathx.Rect{X: prof.X + w + 10, Y: prof.Y, W: max(0, prof.W-w-10), H: prof.H}
	if n := profileNote(p.profile); !project.CheckOnlyProfile(p.profile) && ui.TextSize(n).X <= note.W {
		ui.Text(n, mathx.Vec2{X: note.X, Y: ui.TextY(note)}, th.TextDisabled)
	}
	if before.Build.Target != p.buildTarget() {
		p.arch = ""
		p.startMuted = false
	}
	if p.profile != Release {
		p.stored, p.split, p.singlePackage = false, false, false
	}
	if p.current() != before {
		p.resetResult()
	}
	checkOnly := project.CheckOnlyProfile(p.profile)
	out := p.output()
	if checkOnly {
		row := ui.Cursor().Next(th.RowHeight + 4)
		message := profileNote(p.profile)
		ui.TextIn(row, widgets.Elide(ui, message, row.W), th.TextDim, uicore.AlignLeft)
		ui.MouseOver(ui.ID("profile.description"), row)
		widgets.Tooltip(ui, ui.ID("profile.description"), message)
	} else {
		p.outputRow(ui, out)
	}
	p.actions(ui, out, checkOnly)
}

func (p *Panel) outputRow(ui *uicore.Context, out string) {
	th := &ui.Theme
	row := field(ui, i18n.Tr("editor.export.output", "Output"))
	bw := float32(0)
	if p.d.PickFolder != nil {
		bw = row.H + 4
		if p.out != "" {
			bw += row.H + 4
		}
	}
	field := mathx.Rect{X: row.X, Y: row.Y, W: max(0, row.W-bw), H: row.H}
	ui.Box(field, th.Radius.Field, th.Background, th.Border)
	inner := mathx.Rect{X: field.X + 8, Y: field.Y, W: max(0, field.W-16), H: field.H}
	if out != p.shownOf || inner.W != p.shownW {
		p.shownOf, p.shownW, p.shown = out, inner.W, out
		if ui.TextSize(out).X > inner.W {
			rs := []rune(out)
			for len(rs) > 1 && ui.TextSize("…"+string(rs)).X > inner.W {
				rs = rs[1:]
			}
			p.shown = "…" + string(rs)
		}
	}
	shown := p.shown
	ui.PushClip(inner)
	ui.Text(shown, mathx.Vec2{X: inner.X, Y: ui.TextY(field)}, th.Text)
	ui.PopClip()
	widgets.Tooltip(ui, ui.ID("outtip"), out)
	ui.MouseOver(ui.ID("outtip"), field)
	if p.d.PickFolder != nil {
		bx := field.X + field.W + 4
		if widgets.IconButton(ui, ui.ID("browse"), mathx.Rect{X: bx, Y: row.Y, W: row.H, H: row.H}, "file.folder", i18n.Tr("editor.export.choose_the_output_folder", "Choose the output folder")) && p.running == nil {
			p.d.PickFolder(filepath.Dir(out), func(dir string) {
				if p.running == nil && dir != "" {
					p.out = dir
					p.resetResult()
				}
			})
		}
		if p.out != "" && widgets.IconButton(ui, ui.ID("default"), mathx.Rect{X: bx + row.H + 4, Y: row.Y, W: row.H, H: row.H}, "ui.close", i18n.Tr("editor.export.back_to_the_default_folder", "Back to the default folder")) && p.running == nil {
			p.out = ""
			p.resetResult()
		}
	}
}

func (p *Panel) actions(ui *uicore.Context, out string, checkOnly bool) {
	th := &ui.Theme
	x := p.d.Exporter
	ui.Cursor().Next(2)
	busy := p.running != nil
	done := p.rep != nil && p.rep.Published && !p.rep.Blocked && p.rep.Out != ""
	bar := ui.Cursor().Next(th.RowHeight + 6)
	start := bar.X
	if bar.W > 450 {
		start += labelW
	}
	bx := start
	action := func(id, icon, title string, primary bool) bool {
		if bx > start && bx+ui.TextSize(title).X+40 > bar.X+bar.W {
			bar = ui.Cursor().Next(bar.H)
			bx = start
		}
		return p.action(ui, id, &bx, bar.Y, bar.H, icon, title, !busy, primary)
	}
	if !checkOnly && action("export", "file.export", i18n.Tr("editor.export.action.export", "Export"), true) {
		p.export(out)
	}
	if action("check", "ui.check", i18n.Tr("editor.export.action.check", "Check"), checkOnly) {
		p.check()
	}
	if store, ok := x.(services.ContentStore); ok && p.d.PickFolder != nil && p.d.Tasks != nil && p.d.Ask != nil && action("cache", "file.folder", cacheTitle(), false) {
		p.d.PickFolder(filepath.Dir(out), func(folder string) { p.inspectStore(store, folder, nil) })
	}
	if done {
		if action("reveal", "file.folder", i18n.Tr("editor.export.action.reveal", "Open Folder"), false) {
			if err := x.Reveal(p.rep.Out); err != nil {
				p.msg = i18n.Tr("editor.export.reveal_error", "Cannot open the folder. {error}", i18n.Str("error", err.Error()))
			}
		}
		if rn, ok := x.(runner); ok && action("run", "play.start", i18n.Tr("editor.export.action.run", "Run"), false) {
			if err := rn.Run(p.rep.Out, p.builtTarget); err != nil {
				p.msg = i18n.Tr("editor.export.run_error", "Cannot start the game. {error}", i18n.Str("error", err.Error()))
			}
		}
	}
	if done && p.available {
		r := indent(ui.Cursor().Next(th.RowHeight + 4))
		text := i18n.Tr("editor.export.compare", "Compare with previous build")
		if p.comparing {
			text = i18n.Tr("editor.export.all_assets", "Show all assets")
		}
		if widgets.ButtonRect(ui, ui.ID("compare"), r, text) && !busy {
			p.clearFocus()
			p.comparing = !p.comparing
			p.scroll = 0
		}
	}
	p.progress(ui)
}

// progress shows the running task as a bar with its stage, or the last result as a line with an icon.
func (p *Panel) progress(ui *uicore.Context) {
	th := &ui.Theme
	if p.running != nil {
		s, _ := p.stage.Load().(string)
		pct := p.running.Progress()
		row := indent(ui.Cursor().Next(th.RowHeight))
		cancel := mathx.Rect{X: row.X + row.W - row.H, Y: row.Y, W: row.H, H: row.H}
		track := mathx.Rect{X: row.X, Y: row.Y + row.H/2 - 3, W: max(0, row.W-row.H-8), H: 6}
		ui.RoundRect(track, 3, th.Widget)
		ui.RoundRect(mathx.Rect{X: track.X, Y: track.Y, W: track.W * mathx.Clamp(pct, 0, 1), H: track.H}, 3, th.Accent)
		if widgets.IconButton(ui, ui.ID("cancel"), cancel, "ui.close", i18n.Tr("editor.export.cancel", "Cancel")) {
			p.running.Cancel()
		}
		line := indent(ui.Cursor().Next(ui.LineHeight() + 2))
		ui.PushClip(line)
		ui.Text(strconv.Itoa(int(pct*100))+"%  "+s, mathx.Vec2{X: line.X, Y: line.Y}, th.TextDim)
		ui.PopClip()
		return
	}
	if p.msg == "" {
		return
	}
	icon, col := "log.info", th.TextDim
	switch e, w := errorCount(p.issues); {
	case p.rep != nil && p.rep.Published && !p.rep.Blocked && p.rep.Out != "" && e == 0:
		icon, col = "status.ok", th.Ok
	case e > 0 || (p.rep != nil && p.rep.Blocked):
		icon, col = "log.error", th.Error
	case w > 0:
		icon, col = "status.warning", th.Warn
	case p.rep == nil && len(p.issues) == 0:
		icon, col = "status.ok", th.Ok
	}
	row := indent(ui.Cursor().Next(0))
	widgets.IconAt(ui, mathx.Rect{X: row.X, Y: row.Y + (row.H-16)/2, W: 16, H: 16}, icon, col)
	ui.PushClip(row)
	ui.Text(p.msg, mathx.Vec2{X: row.X + 22, Y: ui.TextY(row)}, col)
	ui.PopClip()
	tip := p.msg
	if p.rep != nil && p.rep.Out != "" {
		tip = p.rep.Out
	}
	widgets.Tooltip(ui, ui.ID("msgtip"), tip)
	ui.MouseOver(ui.ID("msgtip"), row)
}

func (p *Panel) results(ui *uicore.Context, r mathx.Rect) {
	p.selectedBounds = mathx.Rect{}
	th := &ui.Theme
	lines := p.lines(ui)
	head := mathx.Rect{X: r.X, Y: r.Y, W: r.W, H: th.RowHeight}
	title := i18n.Tr("editor.export.report", "Report")
	if e, w := errorCount(p.issues); e > 0 {
		title += " · " + i18n.TrN("editor.export.errors", int64(e), "{n} error", "{n} errors")
	} else if w > 0 {
		title += " · " + i18n.TrN("editor.export.warnings", int64(w), "{n} warning", "{n} warnings")
	}
	ui.Text(title, mathx.Vec2{X: head.X, Y: ui.TextY(head)}, th.TextDim)
	list := mathx.Rect{X: r.X, Y: head.Y + head.H + 4, W: r.W, H: max(0, r.H-head.H-4)}
	ui.Box(list, th.Radius.Field, th.PanelAlt, th.Border)
	n := len(lines)
	if p.rep != nil && !p.rep.Blocked {
		if p.comparing {
			n = len(p.changes)
			lines = nil
		} else {
			n += len(p.rep.Assets)
		}
	}
	if n == 0 && p.comparing {
		ui.TextIn(list, i18n.Tr("editor.export.unchanged", "No asset changes"), th.TextDim, uicore.AlignCenter)
		return
	}
	if n == 0 {
		ui.TextIn(list, i18n.Tr("editor.export.report_empty", "Check or export to see the report here"), th.TextDisabled, uicore.AlignCenter)
		return
	}
	inner := mathx.Rect{X: list.X + 4, Y: list.Y + 4, W: list.W - 8, H: list.H - 8}
	p.revealAsset(len(lines), th.RowHeight+2, inner.H)
	widgets.VirtualList(ui, ui.ID("rows"), inner, n, th.RowHeight+2, &p.scroll, func(i int, rr mathx.Rect) {
		if i%2 == 1 {
			ui.Rect(rr, th.Panel)
		}
		id := uicore.IDSeq(ui.ID("reportRow"), i)
		var l line
		if i < len(lines) {
			l = lines[i]
			if i < len(p.issues) && p.d.Nav != nil {
				d := p.issues[i].Subject
				if d.File != "" {
					if ui.Clicked(id, rr) {
						p.d.Nav.Open(context.At(d.File, d.Line, d.Col))
					}
					widgets.Tooltip(ui, id, l.text)
				}
			}
		} else {
			rows := p.rep.Assets
			if p.comparing {
				rows = p.changes
			}
			row := rows[i-len(lines)]
			if !p.comparing && row.ID == p.selectedAsset && !p.selectedAsset.IsZero() {
				p.selectedBounds = rr
				ui.Rect(rr, th.Selection)
			}
			l = line{text: row.Path, right: strconv.FormatInt(row.Stored, 10) + " B", icon: "panel.references", col: th.Text}
			tip := row.Path + " · " + row.Bundle + "\n" + row.ID.String() + "\n" + i18n.Tr("editor.export.sizes", "Prepared {raw} B · Stored {stored} B", i18n.Str("raw", strconv.FormatInt(row.Size, 10)), i18n.Str("stored", strconv.FormatInt(row.Stored, 10)))
			tip += p.footprint(row)
			if p.comparing {
				l.right = strconv.FormatInt(row.Delta, 10) + " B"
				if row.Delta > 0 {
					l.right = "+" + l.right
				}
				l.text = row.Change + " · " + row.Path
				tip = l.text + "\n" + row.ID.String()
			}
			if ui.Clicked(id, rr) && p.d.ShowReferences != nil {
				p.d.ShowReferences(row.ID)
			}
			widgets.Tooltip(ui, id, tip)
		}
		if ui.Hot() == id {
			ui.Rect(rr, th.Selection)
		}
		tx := rr.X + 6
		if l.icon != "" {
			widgets.IconAt(ui, mathx.Rect{X: rr.X + 4, Y: rr.Y + (rr.H-16)/2, W: 16, H: 16}, l.icon, l.col)
			tx += 22
		}
		rw := float32(0)
		if l.right != "" {
			rw = ui.TextSize(l.right).X + 16
			ui.TextIn(mathx.Rect{X: rr.X, Y: rr.Y, W: rr.W - 6, H: rr.H}, l.right, th.TextDim, uicore.AlignRight)
		}
		ui.PushClip(mathx.Rect{X: rr.X, Y: rr.Y, W: max(0, rr.W-rw), H: rr.H})
		ui.Text(l.text, mathx.Vec2{X: tx, Y: ui.TextY(rr)}, l.col)
		ui.PopClip()
	})
}

// ShowReport shows a finished export, for tests and screenshots.
func (p *Panel) ShowReport(target, profile string, rep services.ExportReport, msg string) {
	p.clearFocus()
	p.builtTarget, p.builtProfile, p.builtPreset = target, profile, ""
	rep.Published = !rep.Blocked && rep.Out != ""
	p.target, p.profile, p.rep, p.issues, p.msg = target, profile, &rep, rep.Issues, msg
}

func indent(r mathx.Rect) mathx.Rect {
	return mathx.Rect{X: r.X + labelW, Y: r.Y, W: max(0, r.W-labelW), H: r.H}
}

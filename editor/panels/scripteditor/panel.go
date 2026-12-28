package scripteditor

import (
	"path"
	"strconv"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/code"
	"go.akarpov.ru/aego/editor/core/code/highlight"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/langsvc"
	"go.akarpov.ru/aego/script/source"
	"go.akarpov.ru/aego/script/workspace"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	debounce   = 0.15
	hoverDelay = 0.5
	noteTime   = 4.0
)

type compState struct {
	setting bool
	open    bool
	start   int
	items   []langsvc.Item
	view    []int
	sel     int
}

type hoverSource struct {
	revision, analysis, stop, settings uint64
	frame                              int
}

type hoverState struct {
	source  hoverSource
	live    string
	off     int
	since   float64
	done    bool
	ok      bool
	info    langsvc.Hover
	hasDiag bool
	dg      diag.Diagnostic
	builtin bool
}

type findState struct {
	open      bool
	replace   bool
	matchCase bool
	focus     bool
	query     string
	repl      string
}

type mark struct {
	rev    uint64
	off    int
	anchor int
	snap   *workspace.Snapshot
}

// requestEpoch is deliberately non-zero-sized: a pending callback retains its identity even when the same document and revision are reset and reused.
type requestEpoch struct{ _ byte }

type panelRequest struct {
	doc   *document.ScriptDocument
	code  *code.Doc
	path  string
	epoch *requestEpoch
}

type Panel struct {
	tools      toolMenu
	resetTools bool
	tests      fileTests
	debug      debugText
	followLine int
	agentMarks []agentMark
	host       *Host
	doc        *document.ScriptDocument
	releaseDoc func()
	fid        core.ID
	clone      bool
	idx        int
	own        code.Selection
	ownRev     uint64
	ownSet     bool
	primVer    uint64
	mini       mapView
	scrollX    float32
	scrollY    float32
	lastRev    uint64
	sentRev    uint64
	sentCode   *code.Doc
	sentPath   string
	editedAt   float64
	askedAt    float64
	waiting    bool
	snap       *workspace.Snapshot
	snapRev    uint64
	epoch      *requestEpoch
	semAt      uint64
	semVer     uint64
	marksAt    uint64
	diags      []diag.Diagnostic
	marks      map[int]diag.Severity
	sem        []highlight.Sem
	occ        []highlight.Sem
	occWrite   []bool
	occCur     int
	occT       settle
	brKey      mark
	brA        int
	brB        int
	brState    code.BracketState
	block      code.Block
	blockOK    bool
	blockKey   mark
	guides     []int
	guideAt    int
	views      map[int]*lineView
	comp       compState
	hover      hoverState
	find       findState
	outline    outlineState
	peek       peekState
	sig        sigState
	sigKey     mark
	inlays     map[int][]inlay
	inlayKey   mark
	inlayVer   uint64
	selStack   []code.Selection
	selTop     code.Selection
	crumbs     []crumb
	crumbKey   mark
	lens       []lens
	lensKey    mark
	note       string
	noteAt     float64
	noteSource *hoverSource
	blinkAt    float64
	flashLine  int
	flashAt    float64
	conflict   bool
	dragging   bool
	reveal     bool
	wantFocus  bool
	area       mathx.Rect
	caret      mathx.Vec2
	lineH      float32
	viewLines  int
	line       []byte
	pad        float32
	pid        string
}

func newPanel(h *Host, d *document.ScriptDocument) *Panel {
	focus := core.IDOf("code/" + d.Path)
	if d.ID != 0 {
		focus = core.IDSeq(core.IDOf("code.document"), int(d.ID))
	}
	return &Panel{
		host:       h,
		doc:        d,
		releaseDoc: d.RetainView(),
		conflict:   d.Conflict,
		fid:        focus,
		lastRev:    ^uint64(0),
		sentRev:    ^uint64(0),
		marksAt:    ^uint64(0),
		marks:      map[int]diag.Severity{},
		views:      map[int]*lineView{},
		inlays:     map[int][]inlay{},
		hover:      hoverState{off: -1},
		flashLine:  -1,
		occCur:     -1,
	}
}

func (p *Panel) ID() string {
	if p.pid == "" {
		p.pid = PanelID(p.doc.Path)
		if p.clone {
			p.pid += "#" + strconv.Itoa(p.idx)
		}
	}
	return p.pid
}

func (p *Panel) Title() string {
	return p.host.tabTitle(p.doc.Path)
}

func (p *Panel) Scope() string {
	return Scope
}

func (p *Panel) file() (source.FileID, bool) {
	if p.foreignSource() {
		return source.NoFile, false
	}
	return p.host.ws.FileID(p.doc.Path)
}

func (p *Panel) foreignSource() bool {
	return previewPath(p.doc.Path) || context.IsTestFixture(p.doc.Path) || p.doc.Code.GLSL || (p.assetSource() && path.Ext(p.doc.Path) != document.ScriptExt && path.Ext(p.doc.Path) != ".meta")
}

func (p *Panel) synced() bool {
	return p.snap != nil && p.snapRev == p.doc.Code.Rev()
}

func (p *Panel) request() panelRequest {
	return panelRequest{doc: p.doc, code: p.doc.Code, path: p.doc.Path, epoch: p.epoch}
}

func (p *Panel) requestCurrent(r panelRequest) bool {
	return p.doc == r.doc && p.doc != nil && p.doc.Code == r.code && p.doc.Path == r.path && p.epoch == r.epoch
}

func (p *Panel) resync() {
	p.resetTools = true
	p.tools = toolMenu{}
	p.debug = debugText{}
	p.tests = fileTests{}
	p.epoch = &requestEpoch{}
	p.lastRev, p.sentRev, p.marksAt = ^uint64(0), ^uint64(0), ^uint64(0)
	p.sentCode, p.sentPath = nil, ""
	p.snap, p.diags, p.sem = nil, nil, nil
	p.clearOcc()
	p.occT = settle{}
	p.brKey, p.blockKey, p.crumbKey, p.lensKey, p.inlayKey = mark{}, mark{}, mark{}, mark{}, mark{}
	p.crumbs, p.lens, p.selStack = p.crumbs[:0], p.lens[:0], p.selStack[:0]
	clear(p.inlays)
	p.inlayVer++
	p.semVer++
	clear(p.views)
	p.mini.ready = false
	p.hover = hoverState{off: -1}
	p.comp.open = false
	p.peek.open = false
	p.sig.open = false
	p.outline.open = false
	p.conflict = p.doc.Conflict
}

func (p *Panel) push() uint64 {
	c := p.doc.Code
	if c == p.sentCode && p.doc.Path == p.sentPath && c.Rev() == p.sentRev {
		return p.host.lang.Current()
	}
	p.sentCode, p.sentPath, p.sentRev = c, p.doc.Path, c.Rev()
	if p.foreignSource() {
		return p.host.lang.Current()
	}
	p.host.ws.SetOverlay(p.doc.Path, c.Bytes())
	return p.host.lang.Invalidate()
}

func (p *Panel) ask(now float64) {
	p.waiting, p.askedAt = false, now
	gen := p.push()
	request := p.request()
	rev := p.sentRev
	file, ok := p.file()
	if !ok {
		return
	}
	p.host.lang.Analyze(gen, file, func(r langsvc.Result) {
		if p.requestCurrent(request) {
			p.receive(rev, r)
		}
	})
}

func (p *Panel) receive(rev uint64, r langsvc.Result) {
	file, ok := p.file()
	if !ok || r.Snap == nil || (p.snap != nil && rev < p.snapRev) {
		return
	}
	p.host.setLive(r.Snap)
	p.snap, p.snapRev, p.semAt = r.Snap, rev, rev
	p.diags = p.diags[:0]
	for _, d := range r.Diagnostics {
		if d.Primary.File == file && d.Severity != diag.Info {
			p.diags = append(p.diags, d)
		}
	}
	p.sem = p.sem[:0]
	for _, t := range r.Tokens {
		p.sem = append(p.sem, highlight.Sem{Start: int(t.Span.Start), End: int(t.Span.End), Kind: semKind(t.Kind)})
	}
	p.semVer++
	p.marksAt = ^uint64(0)
	p.remap()
}

func (p *Panel) remap() {
	c := p.doc.Code
	rev := c.Rev()
	if p.semAt == rev {
		return
	}
	n := 0
	for _, d := range p.diags {
		s, e, ok := c.MapSpan(p.semAt, int(d.Primary.Start), int(d.Primary.End))
		if !ok {
			continue
		}
		d.Primary.Start, d.Primary.End = uint32(s), uint32(e)
		p.diags[n] = d
		n++
	}
	p.diags = p.diags[:n]
	m := 0
	for _, t := range p.sem {
		s, e, ok := c.MapSpan(p.semAt, t.Start, t.End)
		if !ok || e-s != t.End-t.Start {
			continue
		}
		p.sem[m] = highlight.Sem{Start: s, End: e, Kind: t.Kind}
		m++
	}
	p.sem = p.sem[:m]
	p.semAt = rev
	p.semVer++
	p.marksAt = ^uint64(0)
}

func (p *Panel) updateMarks() {
	c := p.doc.Code
	if p.marksAt == c.Rev() {
		return
	}
	p.marksAt = c.Rev()
	clear(p.marks)
	for _, d := range p.diags {
		l := c.Line(int(d.Primary.Start))
		if s, has := p.marks[l]; !has || d.Severity < s {
			p.marks[l] = d.Severity
		}
	}
}

func (p *Panel) sync(now float64) {
	if p.doc.ReadOnly {
		return
	}
	if p.clone {
		p.follow()
		p.remap()
		return
	}
	c := p.doc.Code
	if c.Rev() != p.lastRev {
		p.lastRev = c.Rev()
		p.editedAt = now
		p.waiting = true
	}
	switch {
	case p.waiting && (now-p.editedAt >= debounce || p.askedAt == 0):
		p.ask(now)
	case !p.waiting && !p.synced() && now-p.askedAt > 1:
		p.ask(now)
	}
	p.remap()
}

func (p *Panel) snapOffset() (int, bool) {
	if p.snap == nil {
		return 0, false
	}
	return p.doc.Code.Unmap(p.snapRev, p.doc.Code.Cursor())
}

func (p *Panel) diagAt(off int) (diag.Diagnostic, bool) {
	var best diag.Diagnostic
	found := false
	for _, d := range p.diags {
		s, e := int(d.Primary.Start), int(d.Primary.End)
		if e <= s {
			e = s + 1
		}
		if off < s || off >= e {
			continue
		}
		size := e - s
		bs := int(best.Primary.End) - int(best.Primary.Start)
		if !found || d.Severity < best.Severity || (d.Severity == best.Severity && size < bs) {
			best, found = d, true
		}
	}
	return best, found
}

func (p *Panel) noteWhere(n diag.Note) string {
	if p.snap == nil || !n.Span.Valid() {
		return ""
	}
	sm := p.snap.Sources
	line, _ := sm.LineCol(n.Span.File, n.Span.Start)
	return " (" + path.Base(sm.Path(n.Span.File)) + ":" + strconv.Itoa(line) + ")"
}

func (p *Panel) flash(now float64, msg string) {
	p.noteSource = nil
	p.note, p.noteAt = msg, now
}

func (p *Panel) closePopups() {
	p.comp.open = false
	p.peek.open = false
	p.sig.open = false
	p.outline.open = false
	p.hover = hoverState{off: -1}
	p.note = ""
	p.noteSource = nil
}

func (p *Panel) save() {
	if err := p.host.docs().SaveScript(p.doc); err != nil {
		p.host.d.Notices.Notify(context.LevelError, err.Error())
		return
	}
	p.host.d.Notices.Notify(context.LevelInfo, i18n.Note("editor.scripteditor.saved_path", "Saved {path}", i18n.Str("path", p.doc.Path)))
}

func (p *Panel) Draw(f *services.Frame, r mathx.Rect) {
	ui := f.UI
	th := &ui.Theme
	p.restoreSel()
	defer p.saveSel()
	p.sync(ui.Time)
	p.finishNavigation(ui)
	p.resetToolPopups(ui)
	if p.wantFocus {
		p.wantFocus = false
		if f.Focused {
			ui.SetFocus(p.fid)
		}
	}
	if ui.Focus() == p.fid {
		p.host.active = p
	}
	zen := p.inZen()
	y := r.Y
	if zen {
		p.toolPopups(ui, mathx.Rect{X: r.X, Y: y})
		p.headerPopups(ui, mathx.Rect{X: r.X, Y: y}, r.X)
	} else {
		bar := mathx.Rect{X: r.X, Y: y, W: r.W, H: th.RowHeight}
		p.drawBar(ui, bar)
		y += bar.H
		// Keep one text row and existing controls visible in small Code panes.
		reserve := 2 * th.RowHeight
		if p.conflict || p.doc.Conflict {
			reserve += th.RowHeight + 4
		}
		if p.find.open {
			reserve += th.RowHeight + 4
			if p.find.replace {
				reserve += th.RowHeight
			}
		}
		y += p.drawSourceHint(ui, mathx.Rect{X: r.X, Y: y, W: r.W, H: max(0, r.Y+r.H-y-reserve)})
	}
	y += p.debugBar(ui, mathx.Rect{X: r.X, Y: y, W: r.W, H: max(0, r.Y+r.H-y)})
	if p.conflict || p.doc.Conflict {
		b := mathx.Rect{X: r.X, Y: y, W: r.W, H: th.RowHeight + 4}
		p.drawConflict(ui, b)
		y += b.H
	}
	if p.find.open {
		h := th.RowHeight + 4
		if p.find.replace {
			h = 2*th.RowHeight + 8
		}
		fr := mathx.Rect{X: r.X, Y: y, W: r.W, H: h}
		p.drawFind(ui, fr)
		y += fr.H
	}
	if !zen {
		cr := mathx.Rect{X: r.X, Y: y, W: r.W, H: th.RowHeight - 2}
		p.drawCrumbs(ui, cr)
		y += cr.H
	}
	p.area = mathx.Rect{X: r.X, Y: y, W: r.W, H: max(0, r.Y+r.H-y)}
	p.drawText(ui, p.area)
	p.debugMenu(ui)
	p.drawPopups(ui)
}

func (p *Panel) headerPopups(ui *core.Context, bar mathx.Rect, right float32) float32 {
	if p.doc.Path == playDiffPreview {
		return p.playDifferenceHeader(ui, bar, right)
	}
	if p.doc.Path == replayPreview {
		return p.reportHeader(ui, bar, right)
	}
	if (workspace.IsTest(p.doc.Path) || context.IsTestFixture(p.doc.Path)) && p.host.d.RunTests != nil {
		p.debugHeader(ui, mathx.Rect{X: bar.X, Y: bar.Y}, right)
		return p.testHeader(ui, bar, right)
	}
	return p.debugHeader(ui, bar, right)
}

func (p *Panel) drawBar(ui *core.Context, bar mathx.Rect) {
	th := &ui.Theme
	ui.Rect(bar, th.Header)
	label := p.doc.Path
	if previewPath(label) {
		label = p.Title()
	}
	if p.doc.Dirty() {
		label += " " + document.DirtyMark
	}
	errors, warns := 0, 0
	for _, d := range p.diags {
		if d.Severity == diag.Error {
			errors++
		} else {
			warns++
		}
	}
	right := p.toolsHeader(ui, bar, bar.X+bar.W-th.Padding)
	right = p.headerPopups(ui, bar, right)
	status, failed := p.host.buildStatus()
	if p.doc.ReadOnly || !failed {
		status = ""
	}
	sw := ui.TextSize(status).X
	sr := mathx.Rect{X: right - sw - 8, Y: bar.Y, W: sw + 8, H: bar.H}
	if status == "" {
		sr = mathx.Rect{X: right, Y: bar.Y}
	} else {
		sid := core.IDSeq(p.fid, 4)
		if ui.Clicked(sid, sr) {
			p.host.d.Nav.Open(context.ProblemsAt(""))
		}
		widgets.Tooltip(ui, sid, buildTip())
	}
	col := th.Error
	ui.PushClip(mathx.Rect{X: bar.X, Y: bar.Y, W: max(0, right-bar.X-4), H: bar.H})
	ty := ui.TextY(bar)
	ui.Text(label, mathx.Vec2{X: bar.X + th.Padding, Y: ty}, th.Text)
	if p.doc.Note != "" {
		ui.Text(p.doc.Note, mathx.Vec2{X: bar.X + th.Padding + ui.TextSize(label).X + 16, Y: ty}, th.Warn)
	}
	if errors > 0 || warns > 0 {
		local := i18n.TrN("editor.scripteditor.errors", int64(errors), "{n} error", "{n} errors") + ", " + i18n.TrN("editor.scripteditor.warnings", int64(warns), "{n} warning", "{n} warnings")
		lc := th.Warn
		if errors > 0 {
			lc = th.Error
		}
		ui.Text(local, mathx.Vec2{X: sr.X - ui.TextSize(local).X - 16, Y: ty}, lc)
	}
	ui.Text(status, mathx.Vec2{X: sr.X + 4, Y: ty}, col)
	ui.PopClip()
}

func (p *Panel) drawConflict(ui *core.Context, r mathx.Rect) {
	th := &ui.Theme
	bg := th.Warn
	bg.A = 0.18
	ui.Rect(r, bg)
	message := i18n.Tr("editor.scripteditor.the_file_changed_on_disk", "The file on disk differs from your draft")
	reloadLabel := i18n.Tr("editor.scripteditor.reload", "Reload")
	keepLabel := i18n.Tr("editor.scripteditor.keep_mine", "Keep mine")
	bw := max(float32(96), ui.TextSize(keepLabel).X+12, ui.TextSize(reloadLabel).X+12)
	compact := 2*bw+40 > r.W
	if compact {
		bw = max(0, min(r.H, (r.W-12)/2))
	}
	keep := mathx.Rect{X: r.X + r.W - bw - 4, Y: r.Y + 2, W: bw, H: r.H - 4}
	reload := mathx.Rect{X: keep.X - bw - 4, Y: keep.Y, W: bw, H: keep.H}
	if reload.X-r.X >= 24 {
		badge := mathx.Rect{X: r.X + 2, Y: r.Y, W: 20, H: r.H}
		widgets.IconIn(ui, badge, "status.warning", th.Warn)
		id := core.IDSeq(p.fid, 6)
		ui.MouseOver(id, badge)
		widgets.Tooltip(ui, id, message)
		if ui.TextSize(message).X+28 <= reload.X-r.X {
			ui.Text(message, mathx.Vec2{X: r.X + 24, Y: ui.TextY(r)}, th.Warn)
		}
	}
	button := func(id core.ID, area mathx.Rect, label, icon string) bool {
		if compact {
			return widgets.IconButton(ui, id, area, icon, label)
		}
		return widgets.ButtonRect(ui, id, area, label)
	}
	if button(core.IDSeq(p.fid, 2), reload, reloadLabel, "ui.reset") {
		if err := p.host.docs().ReloadScript(p.doc); err != nil {
			p.host.d.Notices.Notify(context.LevelError, err.Error())
			return
		}
		p.resync()
		p.ownSet = false
	}
	if button(core.IDSeq(p.fid, 3), keep, keepLabel, "ui.check") {
		p.host.docs().KeepScript(p.doc)
		p.host.eachView(p.doc, func(view *Panel) { view.conflict = p.doc.Conflict })
	}
}

func analyzing() string {
	return i18n.Tr("editor.scripteditor.analyzing", "The code is still being analyzed, try again in a moment")
}

func buildTip() string {
	return i18n.Tr("editor.scripteditor.build_tip", "The scripts do not build; click to see the errors in Problems. Hot reload keeps the latest build that worked")
}

package crashes

import (
	"fmt"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project/diagnostics"
	"go.akarpov.ru/aego/project/diagnostics/native"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const ID = "crashes"

type recordings interface {
	CanOpenTape() bool
	OpenPrivateTape(string) error
	PlayRevision() uint64
}

type replayRequest struct {
	id, revision string
	play         uint64
}

type Panel struct {
	provider      *native.Capability
	Tapes         recordings
	pending       *replayRequest
	Metrics       *stats.Diagnostics
	metricsView   bool
	metricsScroll float32
	sharePrompt   bool
	root          string
	nav           services.Navigation
	list          []diagnostics.CrashReport
	at            float64
	scroll        float32
	query         string
	details       *diagnostics.CrashReport
	OpenLocal     func(name string, text []byte)
	confirm       string
	preview       summary.Archive
	detailScroll  float32
	SourceMatches func(string, [32]byte) bool
	Notices       services.Notices
}

func New(root string, nav services.Navigation) *Panel {
	return &Panel{root: root, nav: nav, at: -10}
}

func (p *Panel) ID() string {
	return ID
}

func (p *Panel) Title() string {
	return i18n.Tr("editor.crashes.title", "Crash Reports")
}

func (p *Panel) Draw(f *services.Frame, r mathx.Rect) {
	ui := f.UI
	th := &ui.Theme
	if p.Metrics != nil && p.metricsView {
		p.drawMetrics(ui, r)
		return
	}
	if p.details != nil {
		p.drawDetails(ui, r)
		return
	}
	if f.Now-p.at > 2 {
		p.list, p.at = diagnostics.CrashReports(p.root), f.Now
	}
	if p.Metrics != nil && widgets.Button(ui, i18n.Tr("editor.crashes.counters", "Session metrics")) {
		p.metricsView = true
	}
	if len(p.list) == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.crashes.no_crash_reports_in_aego", "No crash reports in .aego/crash"))
		return
	}
	search := ui.Cursor().Next(0)
	if widgets.SearchField(ui, ui.ID("filter"), search, &p.query) {
		p.scroll = 0
	}
	widgets.Tooltip(ui, ui.ID("filter"), i18n.Tr("editor.crashes.filter", "Find by time, version, code, file or message"))
	rows := make([]int, 0, len(p.list))
	q := strings.ToLower(strings.TrimSpace(p.query))
	for i, c := range p.list {
		if q == "" || strings.Contains(strings.ToLower(title(c)+" "+c.Path), q) {
			rows = append(rows, i)
		}
	}
	top := ui.Cursor().Y
	list := mathx.Rect{X: r.X, Y: top, W: r.W, H: max(0, r.Y+r.H-top)}
	widgets.VirtualList(ui, ui.ID("list"), list, len(rows), th.RowHeight, &p.scroll, func(i int, row mathx.Rect) {
		c := &p.list[rows[i]]
		id := ui.ID(c.Dir)
		more := row
		more.X += row.W - row.H
		more.W = row.H
		row.W -= row.H + 3
		if widgets.IconButtonRect(ui, core.IDSeq(id, 1), more, "ui.more") {
			p.details = c
			p.detailScroll = 0
		}
		widgets.Tooltip(ui, core.IDSeq(id, 1), i18n.Tr("editor.crashes.details", "Stack and export preview"))
		if ui.Clicked(id, row) {
			if len(c.Frames) != 0 {
				p.openFrame(c.Frames[0])
			} else {
				p.details = c
				p.detailScroll = 0
			}
		}
		if ui.Hot() == id {
			ui.Rect(row, th.WidgetHot)
		}
		col := th.Error
		if c.Kind == "spike" {
			col = th.Warn
		}
		label := title(*c)
		if c.Partial {
			label = i18n.Tr("editor.crashes.partial", "Incomplete") + " · " + label
		}
		ui.TextIn(row, widgets.Elide(ui, label, row.W), col, core.AlignLeft)
		widgets.Tooltip(ui, id, label)
	})
}

func title(c diagnostics.CrashReport) string {
	marker := ""
	if c.Recording != "" {
		marker = i18n.Tr("editor.crashes.recorded", "Replay") + " · "
	}
	return marker + strings.Join([]string{c.Time, c.Engine, c.Kind, c.Code, c.Where, "×" + strconv.Itoa(c.Repetitions), c.Message}, "  ")
}

func (p *Panel) openFrame(fr diagnostics.CrashFrame) {
	if fr.Source != ([32]byte{}) && (p.SourceMatches == nil || !p.SourceMatches(fr.Path, fr.Source)) {
		if p.Notices != nil {
			p.Notices.Notify(context.LevelWarn, i18n.Note("editor.crashes.changed", "The script changed after this report. Check its revision before opening the line."))
		}
		return
	}
	p.nav.Open(context.At(fr.Path, fr.Line, fr.Column))
}

func (p *Panel) drawDetails(ui *core.Context, r mathx.Rect) {
	c := p.details
	row := ui.Cursor().Next(0)
	back := row
	back.W = back.H
	if widgets.IconButtonRect(ui, ui.ID("back"), back, "nav.back") {
		if p.confirm != "" {
			p.confirm = ""
		} else if p.preview.Size() != 0 {
			p.preview = summary.Archive{}
		} else {
			p.details = nil
		}
		p.detailScroll = 0
		return
	}
	if p.confirm != "" {
		row.X += row.H + 4
		row.W -= row.H + 4
		ui.TextIn(row, widgets.Elide(ui, title(*c), row.W), ui.Theme.Text, core.AlignLeft)
		widgets.LabelWrapped(ui, i18n.Tr("editor.crashes.remove_note", "Delete this local report and its attachments? Saved ZIPs will be kept."), true)
		if widgets.Button(ui, i18n.Tr("editor.crashes.remove", "Delete report")) {
			err := c.Remove(p.root, p.confirm)
			p.confirm = ""
			if err == nil {
				p.list = nil
				p.details = nil
				p.at = -10
				p.scroll = 0
			} else if p.Notices != nil {
				p.Notices.Notify(context.LevelError, err.Error())
			}
		} else if widgets.Button(ui, i18n.Tr("editor.crashes.cancel", "Cancel")) {
			p.confirm = ""
		}
		return
	}
	export := row
	export.X += row.W - row.H
	export.W = row.H
	preview := p.preview.Size() != 0
	help := i18n.Tr("editor.crashes.preview", "Preview the public summary")
	if preview {
		help = i18n.Tr("editor.crashes.save", "Save this ZIP locally")
	}
	if widgets.IconButtonRect(ui, ui.ID("export"), export, "file.export") {
		var err error
		if preview {
			var path string
			path, err = p.preview.Save(p.root)
			if err == nil && p.Notices != nil {
				p.Notices.Notify(context.LevelInfo, i18n.Note("editor.crashes.saved", "Summary saved to {path}", i18n.Str("path", path)))
			}
		} else {
			p.preview, err = summary.Preview(*c)
			p.detailScroll = 0
		}
		if err != nil && p.Notices != nil {
			p.Notices.Notify(context.LevelError, err.Error())
		}
	}
	widgets.Tooltip(ui, ui.ID("export"), help)
	row.X += row.H + 4
	row.W -= row.H*2 + 8
	if !preview && c.ID != "" {
		del := export
		del.X -= del.W + 4
		row.W = max(0, row.W-del.W-4)
		if widgets.IconButtonRect(ui, ui.ID("remove"), del, "edit.delete") {
			key, err := c.Removal(p.root)
			if err == nil {
				p.confirm = key
			} else if p.Notices != nil {
				p.Notices.Notify(context.LevelError, err.Error())
			}
		}
		widgets.Tooltip(ui, ui.ID("remove"), i18n.Tr("editor.crashes.remove", "Delete report"))
	}
	label := title(*c)
	var lines []string
	if p.preview.Size() != 0 {
		label = fmt.Sprintf("summary.json · ZIP %d B", p.preview.Size())
		lines = widgets.WrapLines(ui, i18n.Tr("editor.crashes.local", "Only the JSON below is included. No replay data. Saving does not send the report."), r.W)
		lines = append(lines, strings.Split(p.preview.Text(), "\n")...)
	} else {
		if ui.Clicked(ui.ID("folder"), row) && ui.Clipboard != nil {
			ui.Clipboard.SetText(c.Dir)
		}
		widgets.Tooltip(ui, ui.ID("folder"), i18n.Tr("editor.crashes.copy", "Copy the local folder path"))
		for _, fr := range c.Frames {
			lines = append(lines, fmt.Sprintf("%s:%d:%d   %s", fr.Path, fr.Line, fr.Column, fr.Function))
		}
		if p.OpenLocal != nil {
			for _, file := range c.Sections {
				lines = append(lines, i18n.Tr("editor.crashes.attachment", "Open {file} in Code", i18n.Str("file", file)))
			}
		}
		lines = append(lines, widgets.WrapLines(ui, c.Message, r.W)...)
		if c.Process > 0 {
			if p.provider == nil {
				capability := native.Detect()
				p.provider = &capability
			}
			provider := i18n.Tr("editor.crashes.os_unconfirmed", "System collector unconfirmed")
			if p.provider.Configured {
				provider = i18n.Tr("editor.crashes.os_configured", "Local collector detected · {provider}", i18n.Str("provider", p.provider.Provider))
			}
			lines = append(lines, fmt.Sprintf("PID %d · %s", c.Process, provider))
		}
		if c.Partial {
			lines = append(lines, i18n.Tr("editor.crashes.partial", "Incomplete"))
		}
		lines = append(lines, c.Omitted...)
	}
	ui.TextIn(row, widgets.Elide(ui, label, row.W), ui.Theme.Text, core.AlignLeft)
	if !preview && c.Recording != "" && p.Tapes != nil {
		if !p.Tapes.CanOpenTape() {
			widgets.LabelDim(ui, i18n.Tr("editor.crashes.stop", "Stop Play to open the saved recording"))
		} else if widgets.Button(ui, i18n.Tr("editor.crashes.replay", "Replay to saved frame")) {
			p.pending = &replayRequest{c.ID, c.Revision, p.Tapes.PlayRevision()}
		}
	}
	top := ui.Cursor().Y
	list := mathx.Rect{X: r.X, Y: top, W: r.W, H: max(0, r.Y+r.H-top)}
	widgets.VirtualList(ui, ui.ID("detail"), list, len(lines), ui.Theme.RowHeight, &p.detailScroll, func(i int, row mathx.Rect) {
		col := ui.Theme.Text
		id := core.IDSeq(ui.ID("line"), i)
		if p.preview.Size() == 0 && (i < len(c.Frames) || p.OpenLocal != nil && i < len(c.Frames)+len(c.Sections)) {
			if ui.Clicked(id, row) {
				if i < len(c.Frames) {
					p.openFrame(c.Frames[i])
				} else {
					file := c.Sections[i-len(c.Frames)]
					data, err := c.LocalSection(p.root, file)
					if err == nil {
						p.OpenLocal(file, data)
					} else if p.Notices != nil {
						p.Notices.Notify(context.LevelError, err.Error())
					}
				}
			}
			if ui.Hot() == id {
				ui.Rect(row, ui.Theme.WidgetHot)
			}
			col = ui.Theme.Accent
		} else {
			ui.MouseOver(id, row)
		}
		ui.TextIn(row, widgets.Elide(ui, lines[i], row.W), col, core.AlignLeft)
		widgets.Tooltip(ui, id, lines[i])
	})
}

// Tick rechecks both identities after drawing, before Play can mutate the workspace.
func (p *Panel) Tick() {
	req := p.pending
	if req == nil {
		return
	}
	p.pending = nil
	if p.Tapes == nil || !p.Tapes.CanOpenTape() || req.play != p.Tapes.PlayRevision() {
		return
	}
	c, err := diagnostics.Find(p.root, req.id)
	if err != nil || c.Revision != req.revision || c.Recording == "" {
		if p.Notices != nil {
			p.Notices.Notify(context.LevelWarn, i18n.Tr("editor.crashes.stale", "The report changed. Reopen it before replaying."))
		}
		return
	}
	if err := p.Tapes.OpenPrivateTape(c.Recording + ".aeplay"); err != nil && p.Notices != nil {
		p.Notices.Notify(context.LevelError, i18n.Note("editor.crashes.unavailable", "Recording unavailable. {reason}", i18n.Str("reason", err.Error())))
	}
}

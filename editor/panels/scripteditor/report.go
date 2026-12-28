package scripteditor

import (
	"fmt"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const CommandReviewRecording = "code.review_recording"
const CommandExportRecording = "code.export_recording"

func (h *Host) reportCommands() []command.Desc {
	return []command.Desc{
		{ID: CommandReviewRecording, Name: "Review Input Recording", Icon: "panel.profiler", Category: "Scripts", Order: 518, Enabled: func() bool {
			t := h.d.Tests
			return h.active != nil && !t.Running && !t.Stale && len(t.Cases) == 1 && t.Cases[0].Report != nil && h.active.doc.Path == t.Request.File && h.active.tests.hash == h.active.documentHash()
		}, Run: func() error { h.reviewReport(h.d.Tests.Cases[0].Report); return nil }},
		{ID: CommandExportRecording, Name: "Save ZIP with Input", Icon: "file.export", Category: "Scripts", Order: 519, Enabled: func() bool { return h.active != nil && h.active.doc.Path == replayPreview && h.reviewed != nil }, Run: h.exportReport},
	}
}

func (h *Host) reviewReport(r *context.TestReport) {
	title := fmt.Sprintf("scenario.zip · %d B", r.Bytes)
	text := i18n.Tr("editor.scripteditor.input_private", "Private recording. Commands may contain typed text. Saving includes all recorded inputs and the test location. No files are sent.")
	h.queue = append(h.queue, func() { h.reviewed = r })
	h.openPreview(replayPreview, title, []byte(text+"\n\n"+r.Preview), 1)
}
func (h *Host) exportReport() error {
	path, err := h.reviewed.Save()
	if err == nil && h.d.Notices != nil {
		h.d.Notices.Notify(context.LevelInfo, i18n.Note("editor.crashes.saved", "Summary saved to {path}", i18n.Str("path", path)))
	}
	return err
}
func (p *Panel) reportHeader(ui *core.Context, bar mathx.Rect, right float32) float32 {
	if p.host.reviewed == nil || bar.W < 50 {
		return right
	}
	title := i18n.Tr("editor.command.code.export_recording", "Save ZIP with Input")
	b := mathx.Rect{Y: bar.Y + 1, H: bar.H - 2, W: min(bar.W*.8, ui.TextSize(title).X+14)}
	b.X = right - b.W
	key := core.IDSeq(p.fid, 904)
	if widgets.ButtonRect(ui, key, b, widgets.Elide(ui, title, b.W-12)) {
		p.host.active = p
		if err := p.host.d.Commands.Run(CommandExportRecording); err != nil {
			p.host.d.Notices.Notify(context.LevelError, err.Error())
		}
	}
	widgets.Tooltip(ui, key, title)
	return b.X - 4
}

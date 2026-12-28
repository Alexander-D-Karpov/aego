package crashes

import (
	"fmt"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (p *Panel) drawMetrics(ui *core.Context, r mathx.Rect) {
	data, st := p.Metrics.Snapshot()
	row := ui.Cursor().Next(0)
	left := row
	left.W = left.H
	if widgets.IconButtonRect(ui, ui.ID("metricsBack"), left, "nav.back") {
		p.metricsView = false
		p.sharePrompt = false
		return
	}
	row.X += left.W + 4
	row.W -= left.W + 4
	action := func(name, icon, tip string) bool {
		b := row
		b.X += b.W - b.H
		b.W = b.H
		row.W -= b.W + 2
		id := ui.ID(name)
		pressed := widgets.IconButtonRect(ui, id, b, icon)
		widgets.Tooltip(ui, id, tip)
		return pressed
	}
	if action("metricsSave", "file.export", i18n.Tr("editor.crashes.metrics_save", "Save local JSON")) {
		dest, err := summary.SaveMetrics(p.root, p.Metrics)
		if p.Notices != nil {
			if err != nil {
				p.Notices.Notify(context.LevelError, err.Error())
			} else {
				p.Notices.Notify(context.LevelInfo, i18n.Note("editor.crashes.saved", "Summary saved to {path}", i18n.Str("path", dest)))
			}
		}
	}
	if action("metricsClear", "edit.delete", i18n.Tr("editor.crashes.metrics_clear", "Clear counters and stop sharing")) {
		p.Metrics.Clear()
		p.sharePrompt = false
		return
	}
	icon, tip := "play.pause", i18n.Tr("editor.crashes.metrics_disable", "Stop collecting and sharing")
	if !st.Enabled {
		icon, tip = "play.start", i18n.Tr("editor.crashes.metrics_enable", "Collect local metrics")
	}
	if action("metricsToggle", icon, tip) {
		p.Metrics.Enable(!st.Enabled)
		p.sharePrompt = false
		return
	}
	label := i18n.Tr("editor.crashes.metrics_local", "Local only")
	if !st.Enabled {
		label = i18n.Tr("editor.crashes.metrics_off", "Off")
	}
	if st.Sharing {
		label = i18n.Tr("editor.crashes.metrics_shared", "Sharing")
	}
	ui.TextIn(row, label, ui.Theme.Text, core.AlignLeft)
	if st.Configured && st.Enabled {
		if st.Sharing {
			if widgets.Button(ui, i18n.Tr("editor.crashes.metrics_revoke", "Stop sharing")) {
				_ = p.Metrics.Share(false)
			}
		} else if p.sharePrompt {
			widgets.LabelWrapped(ui, i18n.Tr("editor.crashes.metrics_privacy", "Send versions and new counters to the project receiver every minute until you stop or close the project?"), true)
			if widgets.Button(ui, i18n.Tr("editor.crashes.metrics_allow", "Allow for this session")) {
				_ = p.Metrics.Share(true)
				p.sharePrompt = false
			}
			if widgets.Button(ui, i18n.Tr("editor.crashes.cancel", "Cancel")) {
				p.sharePrompt = false
			}
			return
		} else if widgets.Button(ui, i18n.Tr("editor.crashes.metrics_share", "Share metrics…")) {
			p.sharePrompt = true
		}
	}
	widgets.LabelDim(ui, fmt.Sprintf("AEGO %s · %.1f s", data.Engine, float64(data.IntervalMS)/1000))
	if st.Failed > 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.crashes.metrics_failed", "Unsent batches: {count}", i18n.Str("count", fmt.Sprint(st.Failed))))
	}
	top := ui.Cursor().Y
	list := mathx.Rect{X: r.X, Y: top, W: r.W, H: max(0, r.Y+r.H-top)}
	widgets.VirtualList(ui, ui.ID("counters"), list, len(data.Rows), ui.Theme.RowHeight, &p.metricsScroll, func(i int, b mathx.Rect) {
		m := data.Rows[i]
		value := fmt.Sprint(m.Count)
		if m.Unit == "us" {
			value = fmt.Sprintf("%d × %.2f ms", m.Count, float64(m.Sum)/float64(m.Count)/1000)
		}
		left := b
		left.W = b.W * .48
		b.X += left.W
		b.W -= left.W
		ui.TextIn(left, m.Code, ui.Theme.TextDim, core.AlignLeft)
		ui.TextIn(b, value, ui.Theme.Text, core.AlignRight)
	})
}

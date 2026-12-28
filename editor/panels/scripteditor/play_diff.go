package scripteditor

import (
	"fmt"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func (h *Host) showPlayComparison(name string, result context.PlayComparison) {
	var out strings.Builder
	fmt.Fprintf(&out, "- %.12s   #%d…#%d\n+ Play   #%d…#%d\n\n", name, result.First, result.BaseFrames, result.ReplayStart, result.Frames)
	if result.Frame >= 0 {
		fmt.Fprintf(&out, "#%d  %s\n", result.Frame, result.Reason)
	} else {
		fmt.Fprintln(&out, i18n.Tr("editor.play.diff_same", "Recorded inputs, scene entries and timing match."))
	}
	if d := result.TickDifference; d != nil {
		fmt.Fprintf(&out, "\n%s  #%d · t%d · %s %d\n", i18n.Tr("editor.play.diff_tick", "First different fixed tick"), d.Frame, d.Tick, i18n.Tr("editor.play.trace_visit", "Visit"), d.Visit)
		writeDiffSections(&out, d.Sections, true)
	} else if result.CheckedTicks > 0 {
		fmt.Fprintln(&out, i18n.Tr("editor.play.trace_count", "Matching fixed ticks before the end or a journal change: {n}", i18n.Int("n", int64(result.CheckedTicks))))
	}
	fmt.Fprintln(&out)
	if result.FinalMatch {
		fmt.Fprintln(&out, i18n.Tr("editor.play.diff_equal", "Final state hashes match."))
	} else {
		fmt.Fprintln(&out, i18n.Tr("editor.play.diff_unequal", "Final state hashes differ."))
	}
	if result.CheckedTicks == 0 {
		fmt.Fprintln(&out, i18n.Tr("editor.play.diff_limits", "Only final state was compared. An earlier difference may have disappeared."))
	}
	fmt.Fprintln(&out)
	writeDiffSections(&out, result.Sections, false)
	h.queue = append(h.queue, func() { h.playDifference = result.Position })
	h.openPreview(playDiffPreview, name, []byte(out.String()), 1)
}

func writeDiffSections(out *strings.Builder, sections []context.PlaySection, changedOnly bool) {
	for _, v := range sections {
		if changedOnly && v.WasPresent && v.Present && v.WasCovered == v.Covered && v.Before == v.After {
			continue
		}
		key := strings.TrimSpace(v.Kind + " " + v.ID)
		if v.WasPresent && v.Present && v.WasCovered && v.Covered && v.Before == v.After {
			fmt.Fprintf(out, "  %s  %x\n", key, v.After[:8])
			continue
		}
		if v.WasPresent {
			fmt.Fprintf(out, "- %s  %s\n", key, partValue(v.Before, v.WasCovered))
		}
		if v.Present {
			fmt.Fprintf(out, "+ %s  %s\n", key, partValue(v.After, v.Covered))
		}
	}
}

func partValue(v [32]byte, covered bool) string {
	if !covered {
		return i18n.Tr("editor.play.diff_uncovered", "No state hash")
	}
	return fmt.Sprintf("%x", v[:])
}

func (p *Panel) playDifferenceHeader(ui *core.Context, bar mathx.Rect, right float32) float32 {
	h := p.host
	at := h.playDifference
	if h.d.Tapes == nil || at.Visit == 0 || bar.W < 64 {
		return right
	}
	label := i18n.Tr("editor.play.diff_jump", "Go to frame {n}", i18n.Int("n", int64(at.Frame)))
	b := mathx.Rect{Y: bar.Y + 1, H: bar.H - 2, W: min(bar.W*.66, ui.TextSize(label).X+16)}
	b.X = right - b.W
	key := core.IDSeq(p.fid, 905)
	if !h.d.Tapes.CanBrowsePlay() || at.Revision != h.d.Tapes.PlayRevision() {
		ui.TextIn(b, widgets.Elide(ui, i18n.Tr("editor.play.diff_old", "Previous run"), b.W), ui.Theme.TextDim, core.AlignRight)
		return b.X - 4
	}
	if widgets.ButtonRect(ui, key, b, widgets.Elide(ui, label, b.W-8)) {
		req := p.request()
		h.queue = append(h.queue, func() {
			if !p.requestCurrent(req) || !h.owns(p) || h.playDifference != at {
				return
			}
			if err := h.d.Tapes.GoToPlay(at); err != nil {
				h.d.Notices.Notify(context.LevelError, err.Error())
			}
		})
	}
	widgets.Tooltip(ui, key, label)
	return b.X - 4
}

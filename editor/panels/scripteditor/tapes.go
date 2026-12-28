package scripteditor

import (
	"fmt"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	CommandPlayCoverage = "code.play_coverage"
	CommandTraceTicks   = "code.trace_ticks"
	CommandCompareTape  = "code.compare_play"
	CommandSaveTape     = "code.save_play"
	CommandOpenTape     = "code.open_play"
)

type tapeHost interface {
	PlayCoverage() (context.PlayCoverage, error)
	TracePlayTicks() bool
	TogglePlayTrace() error
	PlayRevision() uint64
	ComparePrivateTape(string, uint64) (context.PlayComparison, error)
	CanBrowsePlay() bool
	CanInspectPlay() bool
	PlayPositions(string) []context.PlayPosition
	GoToPlay(context.PlayPosition) error
	CanSaveTape() bool
	CanOpenTape() bool
	SavePrivateTape() error
	PrivateTapes() ([]context.PlayTape, error)
	OpenPrivateTape(string) error
}

type tapePicker struct {
	command  string
	revision uint64
	open     bool
	entries  []context.PlayTape
	codeSearch
}

func (h *Host) tapeCommands() []command.Desc {
	ready := func() bool { return h.active != nil && (h.d.Tests == nil || !h.d.Tests.Running) }
	tapes := h.d.Tapes
	return []command.Desc{
		h.positionCommand(),
		{ID: CommandPlayCoverage, Name: "Inspect Play State", Icon: "panel.history", Category: "Scripts", Order: 518,
			Enabled: func() bool { return ready() && tapes.CanInspectPlay() }, Run: h.showPlayCoverage},
		{ID: CommandTraceTicks, Name: "Record Fixed Tick Hashes", Icon: "play.step", Category: "Scripts", Order: 518,
			Tip:     "Before Play, enable per-tick comparison for all hashed services. Uses up to 16 MiB of history.",
			Enabled: func() bool { return ready() && tapes.CanOpenTape() }, Checked: tapes.TracePlayTicks, Run: tapes.TogglePlayTrace},
		{ID: CommandSaveTape, Name: "Save Private Play Recording", Icon: "file.save", Category: "Scripts", Order: 518,
			Tip:     "Stores gameplay controls, progress and scene history in this project. Text input is refused.",
			Enabled: func() bool { return ready() && tapes.CanSaveTape() }, Run: tapes.SavePrivateTape},
		{ID: CommandOpenTape, Name: "Open Play Recording", Icon: "panel.history", Category: "Scripts", Order: 518,
			Enabled: func() bool { return ready() && tapes.CanOpenTape() },
			Run:     h.selectTape(CommandOpenTape)},
		{ID: CommandCompareTape, Name: "Compare with Play Recording", Icon: "panel.diff", Category: "Scripts", Order: 518, Enabled: func() bool { return ready() && tapes.CanSaveTape() }, Run: h.selectTape(CommandCompareTape)},
	}
}

func (h *Host) selectTape(cmd string) func() error {
	return func() error {
		tapes := h.d.Tapes
		entries, err := tapes.PrivateTapes()
		if err != nil {
			return err
		}
		d := tapePicker{open: true, command: cmd, revision: tapes.PlayRevision(), entries: entries}
		for _, e := range entries {
			d.labels = append(d.labels, fmt.Sprintf("%s · %.1f KiB · %.10s", e.Saved, float64(e.Bytes)/1024, e.Name))
		}
		d.filter()
		h.active.tests.tapes = d
		return nil
	}
}

func (p *Panel) tapePopup(ui *core.Context, b mathx.Rect) {
	d := &p.tests.tapes
	id := core.IDSeq(p.fid, 857)
	if d.open {
		d.open = false
		p.openSearch(ui, id, b)
		if enterKey(ui) {
			return
		}
	}
	if !p.beginSearch(ui, id, 400) {
		*d = tapePicker{}
		return
	}
	defer ui.EndPopup()
	if len(d.entries) == 0 {
		widgets.LabelDim(ui, i18n.Tr("editor.play.tape_empty", "No recordings. Pause Play and save one in Code."))
		return
	}
	if d.command == CommandCompareTape {
		widgets.LabelDim(ui, i18n.Tr("editor.play.diff_help", "Choose a recording to compare with paused Play"))
	} else {
		widgets.LabelDim(ui, i18n.Tr("editor.play.tape_restore", "Replay from scene entry and pause on the last frame"))
	}
	d.list(ui, id, 4, nil, func(i int) {
		name, cmd, rev := d.entries[i].Name, d.command, d.revision
		ui.ClosePopup(id)
		ui.CancelFocus()
		req := p.request()
		h := p.host
		h.queue = append(h.queue, func() {
			if !p.requestCurrent(req) || !h.owns(p) || !h.d.Commands.Enabled(cmd) || h.d.Tapes.PlayRevision() != rev {
				return
			}
			var err error
			if cmd == CommandCompareTape {
				var result context.PlayComparison
				result, err = h.d.Tapes.ComparePrivateTape(name, rev)
				if err == nil {
					h.showPlayComparison(name, result)
				}
			} else {
				err = h.d.Tapes.OpenPrivateTape(name)
			}
			if err != nil {
				h.d.Notices.Notify(context.LevelError, err.Error())
			}
		})
	})
}

func (h *Host) showPlayCoverage() error {
	report, err := h.d.Tapes.PlayCoverage()
	if err != nil {
		return err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "#%d · t%d\n", report.Frame, report.Tick)
	if report.Previous {
		fmt.Fprintln(&out, i18n.Tr("editor.play.coverage_previous", "Last replayable frame. The script is still in a call. Continue to the end of the frame, then pause to inspect its state or save a recording."))
	} else {
		fmt.Fprintf(&out, "%x\n", report.Hash)
	}
	fmt.Fprintln(&out)
	fmt.Fprintln(&out, i18n.Tr("editor.play.coverage_start", "Replay from scene entry at frame {first} · {count} frames to this position", i18n.Int("first", int64(report.Start)), i18n.Int("count", int64(report.Frame-report.Start))))
	if !report.Previous && !report.CanRecord {
		fmt.Fprintln(&out, i18n.Tr("editor.play.coverage_paused", "To save a recording, pause at the end of the history."))
	}
	if report.HasTrace {
		fmt.Fprintln(&out, i18n.Tr("editor.play.coverage_trace", "The recording includes fixed tick hashes."))
	}
	if !report.Previous {
		fmt.Fprintln(&out)
		fmt.Fprintln(&out, i18n.Tr("editor.play.coverage_codecs", "Registered snapshot codecs · capture still requires a completed frame"))
		for _, v := range report.Owners {
			hash := i18n.Tr("editor.play.coverage_hash", "State hash")
			if !v.HasHash {
				hash = i18n.Tr("editor.play.diff_uncovered", "No state hash")
			}
			codec := i18n.Tr("editor.play.coverage_none", "No codec")
			if v.CodecVersion != 0 {
				codec = fmt.Sprintf("v%d", v.CodecVersion)
			}
			fmt.Fprintf(&out, "%-26s  %-20s  %s\n", v.ID, hash, codec)
		}
	}
	h.openPreview(playCoveragePreview, fmt.Sprintf("#%d · t%d", report.Frame, report.Tick), []byte(out.String()), 1)
	return nil
}

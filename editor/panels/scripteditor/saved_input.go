package scripteditor

import (
	"fmt"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const CommandDebugRecording = "code.debug_recording"

type recordingPicker struct {
	codeSearch
	revision      uint64
	open, loading bool
	entries       []scenario.SavedRecording
	err           error
}

func (h *Host) recordingCommand() command.Desc {
	return command.Desc{ID: CommandDebugRecording, Name: "Debug Saved Input", Category: "Scripts", Order: 518, Icon: "play.step",
		Enabled: func() bool {
			return h.active != nil && context.IsScenario(h.active.doc.Path) && !h.d.Tests.Running && !h.debug.session.Running && h.active.tests.recordings == nil
		},
		Run: func() error {
			p := h.active
			d := &recordingPicker{revision: p.doc.Code.Rev(), open: true, loading: true}
			p.tests.recordings = d
			req := p.request()
			name := strings.TrimSuffix(strings.TrimPrefix(p.doc.Path, "tests/scenarios/"), ".scenario.json")
			hash := p.documentHash()
			load, post := h.d.Recordings, h.d.OnMain
			h.d.Submit(func() {
				entries, err := load(name, hash)
				post(func() {
					if !p.requestCurrent(req) || !h.owns(p) || p.tests.recordings != d {
						return
					}
					d.entries, d.err, d.loading = entries, err, false
					for _, v := range entries {
						where := i18n.Tr("editor.scripteditor.recordings_at", "Step {step} · Tick {tick}", i18n.Str("step", fmt.Sprint(v.Step)), i18n.Str("tick", fmt.Sprint(v.Tick)))
						status := "PASS"
						if v.Failed {
							status = "FAIL"
						}
						d.labels = append(d.labels, fmt.Sprintf("%s · %s · %s · %.10s", v.Saved, status, where, v.Ref.Digest))
					}
					d.filter()
				})
			})
			return nil
		}}
}

func (p *Panel) recordingPopup(ui *core.Context, b mathx.Rect) {
	d := p.tests.recordings
	if d == nil {
		return
	}
	id := core.IDSeq(p.fid, 859)
	h := p.host
	if p.doc.Code.Rev() != d.revision || h.active != p || h.d.Tests.Running || h.debug.session.Running {
		p.dismissTool(ui, 859)
		p.tests.recordings = nil
		return
	}
	if d.open {
		d.open = false
		p.openSearch(ui, id, b)
		if enterKey(ui) {
			return
		}
	}
	if !p.beginSearch(ui, id, 500) {
		p.tests.recordings = nil
		return
	}
	defer ui.EndPopup()
	switch {
	case d.loading:
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.recordings_loading", "Finding matching recordings…"))
	case d.err != nil:
		widgets.LabelDim(ui, d.err.Error())
	case len(d.entries) == 0:
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.recordings_empty", "No matching recordings. Check the scenario, input archive and engine version."))
	default:
		widgets.LabelDim(ui, i18n.Tr("editor.scripteditor.recordings_start", "Replay from the start using the current scripts"))
		d.list(ui, id, 4, nil, func(i int) {
			ref := d.entries[i].Ref
			ui.ClosePopup(id)
			ui.CancelFocus()
			p.tests.recordings = nil
			if err := p.runFile(context.TestRequest{Debug: true, Recording: ref}); err != nil {
				p.flash(ui.Time, err.Error())
			}
		})
	}
}

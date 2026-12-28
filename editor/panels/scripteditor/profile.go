package scripteditor

import (
	"fmt"
	"path"
	"strconv"
	"time"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/editor/core/code/timing"
	"go.akarpov.ru/aego/editor/core/context"
	edws "go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const recordCalls = "code.record_calls"

type lineCost struct {
	count      int
	self, host time.Duration
	waits      timing.Waits
}

type timingHit struct {
	line int
	box  mathx.Rect
}

type codeProfile struct {
	hits                 []timingHit
	capture              *trace.Calls
	generation, revision uint64
	file                 string
	hash                 [32]byte
	costs                map[int]lineCost
}

func (h *Host) recording() (bool, bool) {
	src, ok := h.d.Scripts.(context.ScriptRecorder)
	if !ok {
		return false, false
	}
	mode, _, ready := src.ScriptProfile()
	return mode == 2, ready
}

func (h *Host) toggleRecording() error {
	on, ready := h.recording()
	if ready {
		mode := 2
		if on {
			mode = 1
		}
		h.d.Scripts.(context.ScriptRecorder).SetScriptProfile(mode)
	}
	return nil
}

func (p *Panel) recordButton(ui *core.Context, bar mathx.Rect, right float32) float32 {
	on, ready := p.host.recording()
	if !on && !ready || bar.W < 240 {
		return right
	}
	icon := "anim.record"
	label := i18n.Tr("editor.scripteditor.start_calls", "Record script calls")
	if on {
		icon = "play.stop"
		label = i18n.Tr("editor.scripteditor.finish_calls", "Stop recording and show line timings")
	}
	id := core.IDSeq(p.fid, 830)
	b := mathx.Rect{X: right - bar.H, Y: bar.Y + 1, W: bar.H - 2, H: bar.H - 2}
	if !ready {
		ui.MouseOver(id, b)
		widgets.IconIn(ui, b, icon, ui.Theme.TextDim)
		label = i18n.Tr("editor.scripteditor.busy_calls", "Resume the script before changing the recording")
	} else if widgets.IconButtonRect(ui, id, b, icon) {
		p.host.d.Commands.Run(recordCalls)
	}
	widgets.Tooltip(ui, id, label)
	return b.X - 2
}

func (p *Panel) scriptTimings() map[int]lineCost {
	src, ok := p.host.d.Scripts.(context.ScriptRecorder)
	if !ok || path.Ext(p.doc.Path) != ".aes" {
		return nil
	}
	if selected := p.host.d.ScenarioCalls; selected != nil {
		if capture := selected(); capture != nil {
			return p.debug.profile.lines(capture, capture.Context.Generation, p.doc.Path, p.documentHash())
		}
	}
	mode, capture, _ := src.ScriptProfile()
	if mode == 2 || capture == nil {
		p.debug.profile = codeProfile{}
		return nil
	}
	gen, _ := p.host.d.Scripts.Status()
	return p.debug.profile.lines(capture, gen, p.doc.Path, p.documentHash())
}

// Aggregate once per frozen capture and source revision. Host callbacks contribute their own script time.
func (v *codeProfile) lines(c *trace.Calls, generation uint64, file string, hash [32]byte) map[int]lineCost {
	if c == v.capture && v.revision == c.Revision() && v.generation == generation && v.file == file && v.hash == hash {
		return v.costs
	}
	*v = codeProfile{capture: c, generation: generation, revision: c.Revision(), file: file, hash: hash, costs: make(map[int]lineCost)}
	c.Each(func(call trace.Call) {
		if call.File != file || call.Generation != generation || call.SourceHash != hash || call.Truncated || call.Line <= 0 {
			return
		}
		stat := v.costs[call.Line]
		stat.count++
		stat.self += call.Self
		stat.waits.Add(call)
		if call.Host {
			stat.host += call.Self
		}
		v.costs[call.Line] = stat
	})
	return v.costs
}

func (p *Panel) showTiming(ui *core.Context, v lineCost, line int, row mathx.Rect, x float32) {
	for _, l := range p.lens {
		if l.line == line {
			x = max(x, l.rect.X+l.rect.W+12)
		}
	}
	label := fmt.Sprintf("×%d  %.3f ms", v.count, v.self.Seconds()*1000)
	row.W = min(row.X+row.W-x, ui.TextSize(label).X+6)
	if row.W < ui.TextSize(label).X {
		return
	}
	row.X = x
	id := core.IDSeq(core.IDSeq(p.fid, 831), line)
	p.debug.profile.hits = append(p.debug.profile.hits, timingHit{line, row})
	ui.MouseOver(id, row)
	col := ui.Theme.TextDim
	if ui.Hot() == id {
		ui.SetCursorShape(core.CursorPointer)
		col = ui.Theme.Accent
	}
	ui.TextIn(row, label, col, core.AlignLeft)
	widgets.Tooltip(ui, id, i18n.Tr("editor.scripteditor.self_cost", "Self time for calls starting here, including {host} ms in Go. Open Profiler", i18n.Str("host", strconv.FormatFloat(v.host.Seconds()*1000, 'f', 3, 64)))+v.waits.Tooltip())
}

func (p *Panel) timingMouse(ui *core.Context, txt mathx.Rect) {
	v := &p.debug.profile
	for _, h := range v.hits {
		id := core.IDSeq(core.IDSeq(p.fid, 831), h.line)
		if ui.Clicked(id, h.box) && txt.Contains(ui.Mouse()) && p.host.dock != nil {
			file, line := p.doc.Path, h.line+1
			p.host.queue = append(p.host.queue, func() {
				if !p.host.owns(p) || p.doc.Path != file {
					return
				}
				if show := p.host.d.ShowCalls; show != nil {
					show(file, line)
				}
				p.host.dock.Show(edws.Profiler)
			})
		}
	}
	v.hits = v.hits[:0]
}

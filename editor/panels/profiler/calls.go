package profiler

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/editor/core/code/timing"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/state"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type callView struct {
	source     *trace.Calls
	segments   []callSegment
	segment    int
	cache      *callList
	rows       []trace.Call
	filter     string
	file       string
	generation uint64
	line       int
	scroll     float32
	mode       int
	caller     uint64
	back, span int64
}

type callRow struct {
	trace.Call
	count int
	waits timing.Waits
}

func (v *callView) visible() []callRow {
	if len(v.rows) == 0 {
		return nil
	}
	to := v.rows[len(v.rows)-1].Frame
	to -= uint64(min(max(0, v.back), int64(to)))
	from := to - uint64(min(max(0, v.span-1), int64(to)))
	if v.caller != 0 {
		return v.callerChain(from, to)
	}
	q := strings.ToLower(strings.TrimSpace(v.filter))
	var out []callRow
	type key struct {
		gen          uint64
		file, name   string
		line, column int
		host, paused bool
	}
	index := map[key]int{}
	for _, c := range v.rows {
		if c.Frame < from || c.Frame > to || v.file != "" && (c.File != v.file || c.Line != v.line || c.Truncated || c.Generation != v.generation) {
			continue
		}
		if !matchesCall(q, c) {
			continue
		}
		k := key{c.Generation, c.File, c.Name, c.Line, c.Column, c.Host, c.Paused}
		if v.mode == 1 {
			if i, ok := index[k]; ok {
				out[i].Self += c.Self
				out[i].Total += c.Total
				out[i].Instructions += c.Instructions
				out[i].count++
				out[i].waits.Add(c)
				out[i].Truncated = out[i].Truncated || c.Truncated
				continue
			}
			index[k] = len(out)
		}
		row := callRow{Call: c, count: 1}
		row.waits.Add(c)
		out = append(out, row)
	}
	if v.mode == 1 {
		slices.SortStableFunc(out, func(a, b callRow) int {
			if a.Self > b.Self {
				return -1
			}
			if a.Self < b.Self {
				return 1
			}
			return 0
		})
	}
	return out
}

// SetScenario keeps the completed test separate from the live Play recorder.
func (p *Panel) SetScenario(name string, c *trace.Calls) {
	if p.scenario != nil && p.calls.source == p.scenario {
		p.calls = callView{}
	}
	p.scenario, p.scenarioName, p.focusScenario = c, name, c != nil
	if c != nil {
		p.focusFile = ""
	}
}

func (p *Panel) ScenarioCalls() *trace.Calls { return p.scenario }

func (p *Panel) scriptCalls(ui *core.Context) {
	src, ok := p.deps.Scripts.(context.ScriptRecorder)
	if !ok {
		return
	}
	v := &p.calls
	mode, capture, ready := src.ScriptProfile()
	gen, _ := p.deps.Scripts.Status()
	if p.scenario != nil {
		if p.focusScenario {
			p.scroll = max(0, ui.Cursor().Y-p.top-ui.Theme.RowHeight)
			p.focusScenario = false
		}
		widgets.Label(ui, i18n.Tr("editor.profiler.scenario", "Scenario · {name}", i18n.Str("name", p.scenarioName)))
		if widgets.Button(ui, i18n.Tr("editor.profiler.back_to_play", "Show Play recorder")) {
			p.SetScenario("", nil)
			return
		}
		capture, mode, ready = p.scenario, 1, false
		gen = capture.Context.Generation
	}
	if v.source != capture {
		*v = callView{source: capture, span: 1}
		if p.scenario != nil {
			v.mode = 1
		}
	}
	if p.focusFile != "" && mode != 2 && capture != nil {
		v.caller = 0
		v.file, v.line = p.focusFile, p.focusLine
		v.generation = gen
		v.scroll, v.filter, v.back, v.span, v.mode = 0, "", 0, 1, 0
		v.load(capture, true)
		for i := len(v.segments) - 1; i >= 0; i-- {
			if v.segments[i].rows[0].Generation == gen {
				v.selectSegment(i, true)
				break
			}
		}
		p.scroll = max(0, ui.Cursor().Y-p.top-ui.Theme.RowHeight)
		p.focusFile = ""
	}
	opts := []string{i18n.Tr("editor.profiler.calls_off", "Script timing off"), i18n.Tr("editor.profiler.calls_summary", "Script counters"), i18n.Tr("editor.profiler.calls_record", "Record script calls")}
	if ready {
		if widgets.Combo(ui, ui.ID("script.capture"), ui.Cursor().Next(0), &mode, opts, false) {
			src.SetScriptProfile(mode)
			return
		}
	} else if p.scenario == nil {
		widgets.LabelDim(ui, opts[mode])
	}
	if capture == nil {
		return
	}
	widgets.LabelDim(ui, i18n.Tr("editor.profiler.calls_status", "{n} completed · {lost} dropped · {short} truncated", i18n.Str("n", strconv.FormatUint(capture.Revision(), 10)), i18n.Str("lost", strconv.FormatUint(capture.Dropped, 10)), i18n.Str("short", strconv.FormatUint(capture.Truncated, 10))))
	if mode == 2 {
		if ready && widgets.Button(ui, i18n.Tr("editor.profiler.stop_capture", "Stop recording and inspect")) {
			src.SetScriptProfile(1)
		}
		return
	}
	if v.rows == nil && capture.Revision() > 0 {
		v.load(capture, p.scenario != nil)
	}
	if len(v.rows) == 0 {
		return
	}
	opts = []string{i18n.Tr("editor.profiler.call_tree", "Call tree"), i18n.Tr("editor.profiler.self_time", "Rank by self time")}
	if v.caller != 0 {
		if widgets.Button(ui, i18n.Tr("editor.profiler.exit_callers", "Back to recorded calls")) {
			v.caller, v.scroll = 0, 0
		}
	} else if widgets.Combo(ui, ui.ID("script.view"), ui.Cursor().Next(0), &v.mode, opts, false) {
		v.scroll = 0
	}
	if v.caller == 0 {
		if len(v.segments) > 1 && v.file == "" {
			names := make([]string, len(v.segments))
			for i, s := range v.segments {
				names[i] = s.label
			}
			if widgets.Combo(ui, ui.ID("script.segment"), ui.Cursor().Next(0), &v.segment, names, false) {
				v.selectSegment(v.segment, true)
			}
		}
		if v.file != "" {
			if widgets.Button(ui, fmt.Sprintf("×   %s · %d", v.file, v.line)) {
				v.file = ""
				v.scroll = 0
			}
		}
		if widgets.SearchField(ui, ui.ID("script.filter"), ui.Cursor().Next(0), &v.filter) {
			v.scroll = 0
		}
		lo, hi := v.rows[0].Frame, v.rows[len(v.rows)-1].Frame
		frame := int64(hi) - v.back
		if widgets.DragInt64(ui, ui.ID("script.frame"), ui.Cursor().Next(0), &frame, widgets.NumberOpts{Speed: 0.15, HasMin: true, Min: float64(lo), HasMax: true, Max: float64(hi), Suffix: " · " + i18n.Tr("editor.profiler.end_frame", "Last frame")}).Changed {
			v.back = int64(hi) - frame
			v.scroll = 0
		}
		widgets.DragInt64(ui, ui.ID("script.frames"), ui.Cursor().Next(0), &v.span, widgets.NumberOpts{Speed: 0.15, HasMin: true, Min: 1, HasMax: true, Max: float64(hi - lo + 1), Suffix: " · " + i18n.Tr("editor.profiler.frame_count", "Frames")})
		p.rangeControls(ui, v, capture.Dropped)
	}
	widgets.LabelDim(ui, i18n.Tr("editor.profiler.time_columns", "Function · self / total (ms)"))
	p.drawCallRows(ui, v, gen)
}

func (p *Panel) drawCallRows(ui *core.Context, v *callView, gen uint64) {
	list := v.list()
	rows, peak := list.display, list.peak
	h := ui.Theme.RowHeight
	widgets.VirtualList(ui, ui.ID("script.calls"), ui.Cursor().Next(h*float32(min(max(1, len(rows)), 10))), len(rows), h, &v.scroll, func(i int, r mathx.Rect) {
		row := rows[i]
		wid := core.IDSeq(ui.ID("script.row"), i)
		if v.mode == 0 && v.caller == 0 && row.Parent != 0 {
			arrow := mathx.Rect{X: r.X, Y: r.Y, W: r.H, H: r.H}
			if widgets.IconButton(ui, core.IDSeq(wid, 1), arrow, "nav.back", i18n.Tr("editor.profiler.show_callers", "Show callers")) {
				v.caller, v.scroll = row.ID, 0
			}
			r.X += r.H
			r.W = max(0, r.W-r.H)
		}
		if ui.Clicked(wid, r) {
			p.openCall(row.Call, gen)
		}
		col := ui.Theme.Accent
		if row.Host {
			col = ui.Theme.Warn
		}
		col.A = 0.18
		ui.Rect(mathx.Rect{X: r.X, Y: r.Y, W: r.W * float32(row.Total) / float32(peak), H: r.H - 1}, col)
		if ui.Hot() == wid {
			ui.Rect(r, ui.Theme.WidgetHot)
		}
		name := row.Name
		if v.mode == 0 && v.caller == 0 {
			name = strings.Repeat("  ", min(12, row.Depth)) + name
		} else if v.mode == 1 {
			name += fmt.Sprintf(" ×%d", row.count)
		}
		if row.Truncated {
			name += " …"
		}
		timing := ms(row.Self) + " / " + ms(row.Total)
		label := r
		label.W = max(1, r.W-ui.TextSize(timing).X-8)
		ui.TextIn(label, widgets.Elide(ui, name, label.W), ui.Theme.Text, core.AlignLeft)
		ui.TextIn(r, timing, ui.Theme.Text, core.AlignRight)
		tip := fmt.Sprintf("%s:%d · %s · #%d\n%d · %d · %d ops", row.File, row.Line, row.Phase, row.Owner, row.Frame, row.Tick, row.Instructions)
		tip += row.waits.Tooltip()
		if row.Paused {
			tip += "\n" + i18n.Tr("editor.profiler.game_paused", "Game paused")
		}
		if row.Generation != gen {
			tip += "\n" + i18n.Tr("editor.profiler.previous_program", "Earlier script build")
		}
		widgets.Tooltip(ui, wid, tip)
	})
}

func (p *Panel) exportCalls(rows []trace.Call, dropped uint64) {
	if p.deps.Root == "" || p.deps.Notices == nil {
		return
	}
	var buf bytes.Buffer
	err := trace.WriteCallTrace(&buf, rows, dropped)
	var file string
	if err == nil {
		file, err = state.WriteTrace(p.deps.Root, buf.Bytes())
	}
	if err != nil {
		p.deps.Notices.Notify(context.LevelError, i18n.Note("editor.profiler.cannot_save_the_trace_error", "cannot save the trace: {error}", i18n.Str("error", err.Error())))
		return
	}
	p.deps.Notices.Notify(context.LevelInfo, i18n.Note("editor.profiler.trace_saved_to_path_open", "Trace saved to {path}, open it in ui.perfetto.dev", i18n.Str("path", file)))
}

// FocusCalls opens all recorded calls on the line, across the retained frame range.
func (p *Panel) FocusCalls(file string, line int) {
	p.focusFile, p.focusLine = file, line
}

func (p *Panel) openCall(row trace.Call, gen uint64) {
	if row.File == "" || p.deps.Nav == nil {
		return
	}
	if row.Generation != gen || p.deps.SourceMatches != nil && !p.deps.SourceMatches(row.File, row.SourceHash) {
		if p.deps.Notices != nil {
			p.deps.Notices.Notify(context.LevelWarn, i18n.Tr("editor.profiler.previous_program", "Earlier script build"))
		}
		return
	}
	p.deps.Nav.Open(context.At(row.File, max(1, row.Line), max(1, row.Column)))
}

package profiler

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

func matchesCall(query string, c trace.Call) bool {
	if query == "" {
		return true
	}
	if strings.HasPrefix(query, "#") {
		return query[1:] == strconv.FormatUint(c.Owner, 10)
	}
	return strings.Contains(strings.ToLower(c.Name+" "+c.File+" "+c.Phase), query)
}

// The selected row may be filtered by line. Its parents need only belong to the same capture.
func (v *callView) callerChain(first, last uint64) []callRow {
	id := v.caller
	var rows []callRow
	for i := len(v.rows) - 1; i >= 0 && id != 0; i-- {
		c := v.rows[i]
		if c.ID != id {
			continue
		}
		if c.Frame < first || c.Frame > last || len(rows) > 0 && rows[0].Generation != c.Generation {
			break
		}
		row := callRow{Call: c, count: 1}
		row.waits.Add(c)
		rows = append(rows, row)
		id = c.Parent
	}
	if id != 0 && len(rows) > 0 {
		rows[len(rows)-1].Truncated = true
	}
	return rows
}

type callRange struct {
	rows                    []trace.Call
	generation, first, last uint64
	filter, scenario        string
	dropped                 uint64
	self, host              time.Duration
	truncated               bool
}

type callSegment struct {
	rows  []trace.Call
	label string
}

// A reload or a seek starts a separate timeline even if frame numbers overlap.
func (v *callView) load(c *trace.Calls, all bool) {
	v.segments = nil
	rows := c.Snapshot(nil)
	for len(rows) > 0 {
		n := 1
		for n < len(rows) && rows[n].Generation == rows[0].Generation && rows[n].Frame >= rows[n-1].Frame {
			n++
		}
		name := fmt.Sprintf("%d · g%d · %d–%d", len(v.segments)+1, rows[0].Generation, rows[0].Frame, rows[n-1].Frame)
		v.segments = append(v.segments, callSegment{rows[:n:n], name})
		rows = rows[n:]
	}
	v.rows, v.cache = nil, nil
	if len(v.segments) > 0 {
		v.selectSegment(len(v.segments)-1, all)
	}
}

func (v *callView) selectSegment(i int, all bool) {
	v.segment, v.rows, v.cache = i, v.segments[i].rows, nil
	v.back, v.span, v.caller, v.scroll = 0, 1, 0, 0
	if all {
		v.span = int64(v.rows[len(v.rows)-1].Frame-v.rows[0].Frame) + 1
	}
}

type callSelection struct {
	filter, file       string
	line, mode         int
	generation, caller uint64
	back, span         int64
}

type callList struct {
	key     callSelection
	display []callRow
	summary callRange
	peak    time.Duration
}

// Only the filters change while the recorder is frozen.
func (v *callView) list() *callList {
	key := callSelection{v.filter, v.file, v.line, v.mode, v.generation, v.caller, v.back, v.span}
	if v.cache != nil && v.cache.key == key {
		return v.cache
	}
	l := &callList{key: key, display: v.visible(), peak: time.Nanosecond}
	for _, r := range l.display {
		l.peak = max(l.peak, r.Total)
	}
	if v.caller == 0 {
		rows := l.display
		if v.mode != 0 {
			tree := *v
			tree.mode = 0
			rows = tree.visible()
		}
		l.summary = v.rangeSummary(rows)
	}
	v.cache = l
	return l
}

// rangeSummary retains the original IDs and nesting for export. Self times exclude children.
func (v *callView) rangeSummary(rows []callRow) callRange {
	s := callRange{rows: make([]trace.Call, 0, len(rows)), filter: strings.TrimSpace(v.filter)}
	if v.file != "" {
		s.filter += fmt.Sprintf(" %s:%d", v.file, v.line)
	}
	for _, row := range rows {
		c := row.Call
		if len(s.rows) == 0 {
			s.first, s.generation = c.Frame, c.Generation
		}
		if c.Generation != s.generation {
			s.generation = 0
		}
		s.last = c.Frame
		s.rows = append(s.rows, c)
		if c.Truncated {
			s.truncated = true
			continue
		}
		s.self += c.Self
		if c.Host {
			s.host += c.Self
		}
	}
	return s
}

func (s callRange) label() string {
	return fmt.Sprintf("%s %s · g%d · %d–%d · ×%d", s.scenario, s.filter, s.generation, s.first, s.last, len(s.rows))
}

func (p *Panel) rangeControls(ui *core.Context, v *callView, lost uint64) {
	if v.caller != 0 {
		return
	}
	active := v.list().summary
	active.scenario, active.dropped = p.scenarioName, lost
	if len(active.rows) > 0 {
		if widgets.Button(ui, i18n.Tr("editor.profiler.export_calls", "Export anonymous script trace")) {
			p.exportCalls(active.rows, lost)
		}
	}
	if p.baseline == nil {
		if len(active.rows) > 0 && widgets.Button(ui, i18n.Tr("editor.profiler.pin_calls", "Pin range for comparison")) {
			p.baseline = &active
		}
		return
	}
	b := p.baseline
	widgets.LabelWrapped(ui, "A   "+b.label(), true)
	widgets.LabelWrapped(ui, "B   "+active.label(), true)
	if len(active.rows) > 0 {
		line := func(label string, x, y time.Duration) {
			widgets.LabelWrapped(ui, fmt.Sprintf("%s   %s → %s ms (%+.3f)", label, ms(x), ms(y), (y-x).Seconds()*1000), false)
		}
		line(i18n.Tr("editor.profiler.self_total", "Self time"), b.self, active.self)
		line("Go", b.host, active.host)
		if b.truncated || active.truncated || lost != 0 || b.dropped != 0 {
			widgets.LabelWrapped(ui, i18n.Tr("editor.profiler.partial_range", "Incomplete capture. Totals include completed calls only."), true)
		}
	}
	if widgets.Button(ui, i18n.Tr("editor.profiler.clear_range", "Clear comparison")) {
		p.baseline = nil
	}
}

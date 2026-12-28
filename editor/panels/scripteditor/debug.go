package scripteditor

import (
	"crypto/sha256"
	"fmt"
	"path"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/state"
	edws "go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	togglePoint       = "code.breakpoint"
	editPointSettings = "code.edit_breakpoint"
	switchPoint       = "code.switch_breakpoint"
	continueScript    = "code.continue"
	stepInto          = "code.into"
	stepOver          = "code.over"
	stepOut           = "code.out"
	runToCursor       = "code.run_to_cursor"
	breakOnFault      = "code.break_on_fault"
	pauseScript       = "code.pause_script"
)

var debugActions = []string{continueScript, stepOver, stepInto, stepOut, runToCursor}

type inspection struct {
	stack  codeSearch
	stop   uint64
	locals map[int]*variableList
}

type debugView struct {
	inspection inspection
	session    *debugger.Session
	seen       uint64
	expression string
}

type debugText struct {
	editRequest                     debugger.Position
	pointFocus                      core.ID
	filters                         stopPicker
	stackRequested, localsRequested uint64
	pointRow                        int
	drag                            pointDrag
	profile                         codeProfile
	waitScroll                      float32
	diff                            sourceComparison
	menuLine, menuPoint, frame      int
	list                            bool
	search                          string
	scroll                          float32
	stopID                          uint64
	rev                             uint64
	sum                             [32]byte
}

func (h *Host) debugCommands() []command.Desc {
	s := h.debug.session
	if s == nil {
		return nil
	}
	hasCode := func() bool { return h.active != nil && path.Ext(h.active.doc.Path) == ".aes" }
	hasInspection := func() bool {
		return hasCode() || h.active != nil && h.active.doc.Path == playCoveragePreview
	}
	pointAtCursor := func() int {
		if !hasCode() || len(s.Points) == 0 {
			return -1
		}
		pos := h.active.cursorPosition()
		for i := range s.Points {
			if b := &s.Points[i]; b.File == pos.File && b.Line == pos.Line {
				return s.PointIndex(s.SourceStatement(pos, h.active.documentHash()))
			}
		}
		return -1
	}
	resume := func(cmd debugger.Command) func() error {
		return func() error {
			if !s.Waiting() {
				return nil
			}
			var target debugger.Position
			if cmd == debugger.ToCursor {
				return h.active.runTo(s.Statement(h.active.cursorPosition()))
			}
			return s.Resume(s.Stopped().ID, cmd, s.Selected, target)
		}
	}
	return []command.Desc{
		{ID: CommandStopFilter, Name: "Choose Script Stop Filter", Category: "Scripts", Order: 525, Icon: "ui.search", Enabled: hasCode,
			Checked: func() bool { return s.Filter().Kind != "" }, Run: func() error { h.active.debug.filters.open = true; return nil }},
		{ID: "code.watch_selection", Name: "Watch Expression", Category: "Scripts", Order: 523, Icon: "panel.watch",
			Scope: Scope, Shortcut: command.Key(input.KeyF8, command.ModPrimary),
			Enabled: func() bool {
				if !hasCode() || !s.Waiting() || h.d.PinWatch == nil {
					return false
				}
				_, ok := h.active.selectedExpression()
				return ok
			},
			Run: func() error {
				expr, ok := h.active.selectedExpression()
				if !ok {
					return nil
				}
				if _, err := s.Watch(s.Stopped().ID, s.Selected, expr); err != nil {
					return err
				}
				h.debug.expression = expr
				h.d.PinWatch(expr)
				return nil
			}},
		{ID: "code.locals", Name: "Inspect Local Variables", Category: "Scripts", Order: 522, Icon: "panel.watch",
			Enabled: func() bool {
				return hasInspection() && s.Waiting() && s.Selected >= 0 && s.Selected < len(s.Stopped().Stack) && len(s.Stopped().Stack[s.Selected].Variables) > 0
			},
			Run: func() error { h.active.debug.localsRequested = s.Stopped().ID; return nil }},
		{ID: "code.call_stack", Name: "Show Call Stack", Category: "Scripts", Order: 521, Icon: "code.block",
			Enabled: func() bool { return hasInspection() && s.Waiting() && len(s.Stopped().Stack) > 0 },
			Run:     func() error { h.active.debug.stackRequested = s.Stopped().ID; return nil }},
		{ID: "code.loaded_source", Name: "Show Running Source", Category: "Scripts", Order: 515, Enabled: func() bool { return s.Waiting() && s.Selected >= 0 && s.Selected < len(s.Stopped().Stack) }, Run: h.showRunningSource},
		{ID: "code.pin_watch", Name: "Add Expression to Watch", Category: "Scripts", Order: 514, Enabled: func() bool {
			if h.d.PinWatch == nil || !s.Waiting() || strings.TrimSpace(h.debug.expression) == "" {
				return false
			}
			_, err := s.Watch(s.Stopped().ID, s.Selected, h.debug.expression)
			return err == nil
		}, Run: func() error {
			h.d.PinWatch(strings.TrimSpace(h.debug.expression))
			return nil
		}},
		{ID: recordCalls, Name: "Record Script Calls", Category: "Scripts", Order: 511, Enabled: func() bool {
			_, ready := h.recording()
			return ready && hasCode()
		}, Checked: func() bool {
			recording, _ := h.recording()
			return recording
		}, Run: h.toggleRecording},
		{ID: "code.show_owner", Name: "Show Script Owner in Hierarchy", Category: "Scripts", Order: 510, Enabled: func() bool {
			_, ok := h.frameOwner()
			return ok
		}, Run: func() error {
			if id, ok := h.frameOwner(); ok {
				h.showDebugNode(id)
			}
			return nil
		}},
		{ID: "code.breakpoints", Name: "Show Breakpoints", Category: "Scripts", Order: 508, Enabled: hasCode, Run: func() error { h.active.debug.list = true; return nil }},
		{ID: "code.cancel_step", Name: "Cancel Script Step", Category: "Scripts", Order: 509, Enabled: s.CanCancelStep, Run: func() error { s.CancelStep(); return nil }},
		{ID: togglePoint, Name: "Toggle Breakpoint", Category: "Scripts", Scope: Scope, Order: 500, Shortcut: command.Key(input.KeyF9, 0), Enabled: hasCode, Run: func() error {
			pos := h.active.cursorPosition()
			source := h.active.documentHash()
			s.ToggleSource(s.SourceStatement(pos, source), source)
			return nil
		}},
		{ID: editPointSettings, Name: "Edit Breakpoint", Category: "Scripts", Scope: Scope, Order: 521, Icon: "panel.watch", Shortcut: command.Key(input.KeyF9, command.ModPrimary),
			Enabled: func() bool { return pointAtCursor() >= 0 },
			Run: func() error {
				if i := pointAtCursor(); i >= 0 {
					h.active.debug.editRequest = s.Points[i].Position
				}
				return nil
			}},
		{ID: switchPoint, Name: "Enable or Disable Breakpoint", Category: "Scripts", Scope: Scope, Order: 520, Icon: "panel.watch", Shortcut: command.Key(input.KeyF9, command.ModShift),
			Enabled: func() bool { return pointAtCursor() >= 0 },
			Run: func() error {
				index := pointAtCursor()
				if index < 0 {
					return nil
				}
				b := s.Points[index]
				b.Disabled = !b.Disabled
				return s.Configure(index, b)
			}},
		{ID: pauseScript, Name: "Pause Script", Category: "Scripts", Order: 501, Enabled: func() bool { return s.Running && !s.Waiting() }, Run: func() error { s.Pause(); return nil }},
		{ID: continueScript, Name: "Continue Script", Category: "Scripts", Order: 502, Shortcut: command.Key(input.KeyF5, 0), Enabled: s.Waiting, Run: resume(debugger.Continue)},
		{ID: stepOver, Name: "Step Over", Category: "Scripts", Order: 503, Shortcut: command.Key(input.KeyF10, 0), Enabled: s.Waiting, Run: resume(debugger.Over)},
		{ID: stepInto, Name: "Step Into", Category: "Scripts", Order: 504, Shortcut: command.Key(input.KeyF11, command.ModAlt), Enabled: s.Waiting, Run: resume(debugger.Into)},
		{ID: stepOut, Name: "Step Out", Category: "Scripts", Order: 505, Shortcut: command.Key(input.KeyF11, command.ModShift), Enabled: s.Waiting, Run: resume(debugger.Out)},
		{ID: runToCursor, Name: "Run to Cursor", Category: "Scripts", Scope: Scope, Order: 506, Shortcut: command.Key(input.KeyF10, command.ModPrimary), Enabled: func() bool { return s.Waiting() && hasCode() }, Run: resume(debugger.ToCursor)},
		{ID: breakOnFault, Name: "Break on Script Error", Category: "Scripts", Order: 507, Checked: func() bool { return s.BreakOnFault }, Run: func() error { s.BreakOnFault = !s.BreakOnFault; return nil }},
	}
}

func (p *Panel) cursorPosition() debugger.Position {
	l, col := p.doc.Code.LineCol(p.cursor())
	return debugger.Position{File: p.doc.Path, Line: l + 1, Column: col + 1}
}

func (p *Panel) runTo(pos debugger.Position) error {
	s := p.host.debug.session
	if !s.CanRunTo(pos, p.documentHash()) {
		return fmt.Errorf("%s", i18n.Tr("editor.scripteditor.cursor_unavailable", "Choose an executable line in the running version of this file."))
	}
	return s.Resume(s.Stopped().ID, debugger.ToCursor, s.Selected, pos)
}

func (p *Panel) debugKeys(ui *core.Context) bool {
	if p.host.debug.session == nil || ui.AnyPopup() || path.Ext(p.doc.Path) != ".aes" {
		return false
	}
	reg := p.host.d.Commands
	for _, id := range []string{togglePoint, switchPoint, editPointSettings, "code.watch_selection", continueScript, stepOver, stepInto, stepOut, runToCursor, command.PlayPause, command.PlayStepFixed, command.PlayStep} {
		if reg.Pressed(id, ui.Input()) && reg.Enabled(id) {
			if err := reg.Run(id); err != nil {
				p.flash(ui.Time, err.Error())
			}
			return true
		}
	}
	return false
}

func (v *debugView) atStop(id uint64) *inspection {
	if v.inspection.stop != id {
		v.inspection = inspection{stop: id}
	}
	return &v.inspection
}

func (h *Host) followStop() {
	s := h.debug.session
	if s == nil || !s.Waiting() {
		h.debug.inspection = inspection{}
		return
	}
	if s.Stopped().ID == h.debug.seen {
		return
	}
	h.debug.atStop(s.Stopped().ID)
	h.debug.seen = s.Stopped().ID
	h.showFrame(s, s.Stopped(), 0)
}

// Both selection and navigation run in Host.Tick, while the same stop is still live.
func (h *Host) showFrame(s *debugger.Session, st *debugger.Stop, i int) {
	if s != h.debug.session || !s.Waiting() || s.Stopped() != st || st.Generation != s.Generation || i < 0 || i >= len(st.Stack) {
		return
	}
	s.Selected = i
	f := st.Stack[i]
	h.goTo(context.At(f.File, f.Line, max(1, f.Point.Column)), true)
}

func (p *Panel) stoppedFrame() (*debugger.Frame, bool) {
	s := p.host.debug.session
	if s == nil || !s.Waiting() || s.Stopped().Generation != s.Generation || s.Selected < 0 || s.Selected >= len(s.Stopped().Stack) {
		return nil, false
	}
	f := &s.Stopped().Stack[s.Selected]
	if f.File != p.doc.Path {
		return nil, false
	}
	return f, p.documentHash() == f.SourceHash
}

func (p *Panel) documentHash() [32]byte {
	if p.debug.rev != p.doc.Code.Rev() || p.debug.sum == ([32]byte{}) {
		p.debug.rev = p.doc.Code.Rev()
		p.debug.sum = sha256.Sum256(p.doc.Code.Bytes())
	}
	return p.debug.sum
}

func (p *Panel) debugGutter(ui *core.Context, r mathx.Rect, line int, current bool) {
	s := p.host.debug.session
	if s == nil || path.Ext(p.doc.Path) != ".aes" {
		return
	}
	id := core.IDSeq(p.fid, 1000+line)
	pos := debugger.Position{File: p.doc.Path, Line: line}
	hover := ui.MouseOver(id, r)
	if hover {
		ui.SetCursorShape(core.CursorPointer)
		if ui.MousePressed(input.MouseRight) {
			p.debug.menuLine, p.debug.menuPoint = line, 0
			ui.OpenPopup(core.IDSeq(p.fid, 801), ui.Mouse())
		}
	}
	p.pointGesture(ui, id, r, pos, hover)
	col := ui.Theme.Error
	sz := min(r.H-4, r.W-2, float32(10))
	dot := mathx.Rect{X: r.X + (r.W-sz)/2, Y: r.Y + (r.H-sz)/2, W: sz, H: sz}
	shown := false
	for _, b := range s.Points {
		if b.File != pos.File || b.Line != line {
			continue
		}
		shown = true
		title := breakpointLabel(b, s.HasSymbols())
		switch {
		case b.Disabled:
			ui.Box(dot, sz/2, ui.Theme.Code.GutterBg, ui.Theme.TextDim)
		case !b.Bound:
			ui.Box(dot, 2, ui.Theme.Code.GutterBg, ui.Theme.Warn)
		case b.Log != "":
			ui.RoundRect(dot, 2, ui.Theme.Accent)
		case b.Moved:
			ui.Box(dot, sz/2, col, ui.Theme.Warn)
		default:
			ui.RoundRect(dot, sz/2, col)
		}
		if hover {
			widgets.Tooltip(ui, id, fmt.Sprintf("%s · %d", title, b.Hits))
		}
		break
	}
	if !shown && hover {
		col.A = 0.4
		ui.RoundRect(dot, sz/2, col)
		widgets.Tooltip(ui, id, i18n.Tr("editor.scripteditor.add_breakpoint", "Add breakpoint"))
	}
	if current {
		widgets.IconIn(ui, r, "play.start", ui.Theme.Warn)
	}
}

func (p *Panel) debugMenu(ui *core.Context) {
	s := p.host.debug.session
	menu := core.IDSeq(p.fid, 801)
	if s == nil {
		return
	}
	if pos := p.debug.editRequest; pos.Line != 0 {
		p.debug.editRequest = debugger.Position{}
		if index := s.PointIndex(pos); index >= 0 {
			p.debug.menuLine, p.debug.menuPoint = pos.Line, 0
			for _, b := range s.Points[:index] {
				if b.File == pos.File && b.Line == pos.Line {
					p.debug.menuPoint++
				}
			}
			ui.OpenPopup(menu, mathx.Vec2{X: p.area.X + 8, Y: p.area.Y + ui.Theme.RowHeight})
			field := core.IDSeq(core.IDSeq(menu, 100+index), 3)
			ui.SetFocus(field)
			ui.EditBuffer(field, s.Points[index].Condition).SelectAll()
		}
	}
	if !ui.BeginPopup(menu, min(float32(340), ui.Size().X)) {
		if id := p.debug.pointFocus; id != 0 && ui.Focus() == id {
			ui.CancelFocus()
			p.wantFocus = ui.KeyPressed(input.KeyEscape)
		}
		p.debug.pointFocus = 0
		return
	}
	defer ui.EndPopup()
	reg := p.host.d.Commands
	if d, ok := reg.Get(togglePoint); ok && widgets.MenuItemIcon(ui, d.Title(), reg.Shortcut(togglePoint), d.Icon, true, false) {
		pos := debugger.Position{File: p.doc.Path, Line: p.debug.menuLine}
		n := 0
		for _, b := range s.Points {
			if b.File == pos.File && b.Line == pos.Line {
				pos = b.Position
				if n == p.debug.menuPoint {
					break
				}
				n++
			}
		}
		s.ToggleSource(pos, p.documentHash())
		ui.ClosePopup(menu)
		return
	}
	p.editPoint(ui, menu)
	for _, id := range []string{runToCursor, pauseScript, continueScript, stepOver, stepInto, stepOut, breakOnFault} {
		d, ok := reg.Get(id)
		if ok && widgets.MenuItemIcon(ui, d.Title(), reg.Shortcut(id), d.Icon, reg.Enabled(id), d.Checked != nil && d.Checked()) {
			var err error
			if id == runToCursor {
				err = p.runTo(debugger.Position{File: p.doc.Path, Line: p.debug.menuLine})
			} else {
				err = reg.Run(id)
			}
			if err != nil {
				p.flash(ui.Time, err.Error())
			}
			ui.ClosePopup(menu)
		}
	}
}

func (p *Panel) debugBar(ui *core.Context, r mathx.Rect) float32 {
	s := p.host.debug.session
	if s == nil || path.Ext(p.doc.Path) != ".aes" && !(p.doc.Path == playCoveragePreview && s.Waiting()) {
		return 0
	}
	offset := p.waitRow(ui, r)
	if !s.Waiting() || p.debug.stopID != s.Stopped().ID || p.debug.frame != s.Selected {
		p.closeInspection(ui)
	}
	if !s.Waiting() || s.Selected < 0 || s.Selected >= len(s.Stopped().Stack) {
		return offset
	}
	p.debug.stopID, p.debug.frame = s.Stopped().ID, s.Selected
	r.Y += offset
	r.H -= offset
	st := s.Stopped()
	row := ui.Theme.RowHeight
	h := row * float32(max(0, min(3, int(r.H/row)-2)))
	stack := p.debug.stackRequested != 0 || ui.PopupOpen(core.IDSeq(p.fid, 816))
	locals := p.debug.localsRequested != 0 || ui.PopupOpen(core.IDSeq(p.fid, 817))
	if h == 0 && !stack && !locals {
		return offset
	}
	ui.PushClip(mathx.Rect{X: r.X, Y: r.Y, W: r.W, H: h})
	defer ui.PopClip()
	x := r.X + 3
	reg := p.host.d.Commands
	for i, id := range debugActions {
		d, ok := reg.Get(id)
		if !ok {
			continue
		}
		b := mathx.Rect{X: x, Y: r.Y + 1, W: row, H: row - 2}
		wid := core.IDSeq(p.fid, 810+i)
		if widgets.IconButtonRect(ui, wid, b, d.Icon) {
			if err := reg.Run(id); err != nil {
				p.flash(ui.Time, err.Error())
			}
			if !s.Waiting() {
				p.closeInspection(ui)
				return h + offset
			}
		}
		widgets.Tooltip(ui, wid, strings.TrimSpace(d.Title()+"  "+reg.Shortcut(id)))
		x += row + 2
	}
	where := stopLabel(st.Reason)
	if st.Reason == "event" || st.Reason == "signal" || st.Reason == "function" {
		where += " · " + st.Detail
	}
	where += p.host.StopTime()
	if p.host.d.Docs != nil {
		docs := p.host.docs()
		if doc := docs.PlayDoc(); doc != nil {
			where += " · " + path.Base(doc.Path)
			if id, ok := p.host.frameOwner(); ok {
				where += " · " + doc.Scene().Path(doc.Scene().Handle(id))
				if d, ok := reg.Get("code.show_owner"); ok {
					b := mathx.Rect{X: x, Y: r.Y + 1, W: row, H: row - 2}
					wid := core.IDSeq(p.fid, 815)
					if widgets.IconButtonRect(ui, wid, b, d.Icon) {
						reg.Run(d.ID)
					}
					widgets.Tooltip(ui, wid, d.Title()+" · "+where)
					x += row + 2
				}
			}
		}
	}
	box := mathx.Rect{X: x, Y: r.Y + 1, W: max(0, r.X+r.W-x-3), H: row - 2}
	if box.W > 20 || stack {
		p.callStack(ui, box, s, st, where)
	}
	if h < row*2 && !locals {
		return h + offset
	}
	f := st.Stack[s.Selected]
	name := i18n.Tr("editor.scripteditor.locals", "Locals")
	col := ui.Theme.Text
	v := p.host.debug.atStop(st.ID).variables(s.Selected)
	if v.fields == nil {
		for _, field := range f.Variables {
			n := field.Name
			if field.Field {
				n = "self." + n
			}
			v.fields = append(v.fields, n+" · "+strings.Replace(field.Type, "struct:", "", 1)+" = "+field.Text)
		}
		if len(v.fields) == 0 {
			v.fields = []string{"—"}
		}
	}
	fr, match := p.stoppedFrame()
	if fr != nil && !match {
		name = i18n.Tr("editor.scripteditor.source_changed", "Running older source")
		col = ui.Theme.Warn
	}
	if st.Detail != "" && (st.Reason == "fault" || st.Reason == "condition") {
		name = st.Detail
		col = ui.Theme.Error
	}
	label := mathx.Rect{X: r.X + 4, Y: r.Y + row, H: row, W: min(r.W*0.46, ui.TextSize(name).X+8)}
	if fr != nil && !match {
		p.sourceDiff(ui, label, name)
	} else {
		ui.TextIn(label, name, col, core.AlignLeft)
		widgets.Tooltip(ui, core.IDSeq(p.fid, 829), name)
	}
	p.drawVariables(ui, mathx.Rect{X: label.X + label.W, Y: label.Y + 1, W: max(1, r.W-label.W-7), H: row - 2}, s, v)
	if h < row*3 {
		return h + offset
	}
	label.Y += row
	label.W = ui.TextSize(i18n.Tr("editor.scripteditor.watch", "Watch")).X + 8
	ui.TextIn(label, i18n.Tr("editor.scripteditor.watch", "Watch"), ui.Theme.TextDim, core.AlignLeft)
	box = mathx.Rect{X: label.X + label.W, Y: label.Y + 1, W: max(1, (r.W-label.W)*0.50), H: row - 2}
	widgets.TextFieldRect(ui, core.IDSeq(p.fid, 818), box, &p.host.debug.expression, true)
	if p.host.debug.expression != "" && s.Waiting() {
		result, err := s.Watch(st.ID, s.Selected, p.host.debug.expression)
		col = ui.Theme.Text
		if err != nil {
			result = err.Error()
			col = ui.Theme.Warn
		}
		value := mathx.Rect{X: box.X + box.W + 5, Y: label.Y, W: max(1, r.W-label.W-box.W-12), H: row}
		if err == nil && value.W > row*2 && reg.Enabled("code.pin_watch") {
			d, _ := reg.Get("code.pin_watch")
			value.W -= row
			id := core.IDSeq(p.fid, 851)
			if widgets.IconButtonRect(ui, id, mathx.Rect{X: value.X + value.W + 2, Y: label.Y + 1, W: row - 2, H: row - 2}, d.Icon) {
				reg.Run(d.ID)
			}
			widgets.Tooltip(ui, id, d.Title())
		}
		ui.TextIn(value, widgets.Elide(ui, result, value.W), col, core.AlignLeft)
		id := core.IDSeq(p.fid, 852)
		ui.MouseOver(id, value)
		widgets.Tooltip(ui, id, result)
		if ui.RightClicked(id, value) && ui.Clipboard != nil {
			ui.Clipboard.SetText(result)
		}
	}
	return h + offset
}

func (h *Host) LoadDebug(st *state.Editor) {
	s := h.debug.session
	if s == nil {
		return
	}
	_ = s.SetFilter(debugger.Filter{})
	s.BreakOnFault = st.BreakOnFault
	var points []debugger.Breakpoint
	for _, b := range st.Breakpoints {
		points = append(points, debugger.Breakpoint{
			Position: debugger.Position{File: b.File, Line: b.Line, Column: b.Column},
			Anchor:   b.Anchor, Source: b.Source, Condition: b.Condition, Log: b.Log, Every: uint64(b.Every), Disabled: b.Disabled,
		})
	}
	s.SetPoints(points)
}

func (h *Host) SaveDebug(st *state.Editor) {
	s := h.debug.session
	if s == nil {
		return
	}
	st.BreakOnFault = s.BreakOnFault
	st.Breakpoints = nil
	for _, b := range s.Points {
		st.Breakpoints = append(st.Breakpoints, state.Breakpoint{
			File: b.File, Line: b.Line, Column: b.Column, Anchor: b.Anchor, Source: b.Source, Condition: b.Condition, Log: b.Log, Every: int(b.Every), Disabled: b.Disabled,
		})
	}
}

func (h *Host) showDebugNode(id ids.NodeID) {
	h.docs().SetActive(h.docs().PlayDoc().ID)
	h.d.Selection.Select(id)
	h.dock.Show(edws.Hierarchy)
}

func (h *Host) frameOwner() (ids.NodeID, bool) {
	src, ok := h.d.Scripts.(interface {
		FrameOwner(uint64, int) (ids.NodeID, bool)
	})
	s := h.debug.session
	if !ok || s == nil || !s.Waiting() || h.d.Docs == nil || h.docs().PlayDoc() == nil {
		return ids.NodeID{}, false
	}
	id, ok := src.FrameOwner(s.Stopped().ID, s.Selected)
	sc := h.docs().PlayDoc().Scene()
	return id, ok && sc != nil && sc.IsAlive(sc.Handle(id))
}

func stopLabel(reason string) string {
	switch reason {
	case "event", "function", "signal":
		return filterKind(reason)
	case "breakpoint":
		return i18n.Tr("editor.scripteditor.breakpoint_active", "Breakpoint")
	case "pause":
		return i18n.Tr("editor.scripteditor.stop_pause", "Paused")
	case "step":
		return i18n.Tr("editor.scripteditor.stop_step", "Step complete")
	case "cursor":
		return i18n.Tr("editor.scripteditor.stop_cursor", "Reached cursor")
	case "fault":
		return i18n.Tr("editor.scripteditor.stop_fault", "Script error")
	case "condition":
		return i18n.Tr("editor.scripteditor.stop_condition", "Condition error")
	}
	return reason
}

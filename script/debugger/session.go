package debugger

import (
	"errors"
	"strings"
	"time"

	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

type Command uint8

const (
	Continue Command = iota
	Into
	Over
	Out
	ToCursor
)

type Position struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

type Breakpoint struct {
	Position
	Disabled                     bool
	Condition, Log               string
	Every, Hits                  uint64
	Bound, Moved, AwaitingSource bool
	Anchor, Source               [32]byte
}

type Variable = vm.Variable

const MaxInspectDepth = vm.MaxInspectDepth

type Frame struct {
	vm.CallSite
	Variables []Variable
	Node      string
}

type StopTime struct {
	Tick    uint64 `json:"tick,string"`
	Updates uint64 `json:"updates,string"`
}

type Stop struct {
	Time                      *StopTime
	watched                   map[watchKey]watchValue
	ID, Generation, Remaining uint64
	Reason, Detail            string
	Stack                     []Frame
}

type Session struct {
	filter             Filter
	triggers           map[*bytecode.Function]map[int]bool
	entered            []uint64
	Running            bool
	Selected           int
	owner              owner
	Generation         uint64
	BreakOnFault       bool
	Points             []Breakpoint
	Log                []string
	OnLog              func(Position, string)
	Dropped            uint64
	current            *Stop
	machine            *vm.Machine
	serial, root, call uint64
	step               Command
	follow             vm.CoHandle
	wait               vm.WaitInfo
	suspended          *Frame
	OnStepEnd          func(string)
	depth              int
	target             Position
	pending, pause     bool
	program            []*bytecode.Module
	indexOnly          bool
	symbols            bool
	bound              map[*bytecode.Function]map[int]int
	logs               int
}

func (s *Session) Bind(generation uint64, modules []*bytecode.Module) {
	s.bind(generation, modules, false)
}

// Index keeps source locations available in Code without arming a runtime probe.
func (s *Session) Index(generation uint64, modules []*bytecode.Module) {
	s.Cancel()
	s.bind(generation, modules, true)
}

func (s *Session) bind(generation uint64, modules []*bytecode.Module, indexOnly bool) {
	if generation != s.Generation {
		if s.current != nil {
			// A suspended continuation belongs to the old VM, even with a queued Continue.
			s.Cancel()
		} else {
			s.CancelStep()
		}
	}
	s.Generation, s.program, s.indexOnly = generation, modules, indexOnly
	s.symbols = hasStatements(modules)
	s.indexFilter()
	s.rebind()
}

func locate(p Position, modules []*bytecode.Module) (*bytecode.Function, int) {
	for _, m := range modules {
		for i := range m.Functions {
			f := &m.Functions[i]
			if f.File != p.File || f.Symbols == nil {
				continue
			}
			for _, pt := range f.Symbols.Points {
				if pt.Line == p.Line && (p.Column == 0 || pt.Column == p.Column) {
					return f, pt.PC
				}
			}
		}
	}
	return nil, 0
}

// A changed source must match one statement in the same function, even if the old line is executable.
func (s *Session) bindPoint(p *Breakpoint) (*bytecode.Function, int) {
	p.AwaitingSource = false
	f, pc := locate(p.Position, s.program)
	if p.Anchor == [32]byte{} && p.Source != [32]byte{} {
		// A new point in an edited buffer has no statement identity until that exact source loads.
		if f == nil {
			p.AwaitingSource = !s.hasSource(p.File, p.Source)
			return nil, 0
		}
		if f.Symbols.SourceHash() != p.Source {
			p.AwaitingSource = true
			return nil, 0
		}
	}
	if f != nil && (p.Anchor == [32]byte{} || p.Source == f.Symbols.SourceHash()) {
		pt, ok := f.Symbols.At(pc)
		if !ok || p.Anchor != [32]byte{} && p.Anchor != pt.Anchor {
			return nil, 0
		}
		p.Anchor, p.Source = pt.Anchor, f.Symbols.SourceHash()
		return f, pc
	}
	if p.Anchor == [32]byte{} {
		return nil, 0
	}
	var match *bytecode.Function
	var point bytecode.Point
	for _, mod := range s.program {
		for i := range mod.Functions {
			fn := &mod.Functions[i]
			if fn.File != p.File || fn.Symbols == nil {
				continue
			}
			for _, pt := range fn.Symbols.Points {
				if pt.Anchor != p.Anchor {
					continue
				}
				if match != nil {
					return nil, 0
				}
				match, point = fn, pt
			}
		}
	}
	if match == nil {
		return nil, 0
	}
	p.Moved = p.Line != point.Line || p.Column != 0 && p.Column != point.Column
	p.Line, p.Column, p.Source = point.Line, point.Column, match.Symbols.SourceHash()
	return match, point.PC
}

func (s *Session) rebind() {
	s.bound = make(map[*bytecode.Function]map[int]int)
	for i := range s.Points {
		p := &s.Points[i]
		f, pc := s.bindPoint(p)
		p.Bound = f != nil
		if s.indexOnly || !p.Bound || p.Disabled {
			continue
		}
		if s.bound[f] == nil {
			s.bound[f] = make(map[int]int)
		}
		s.bound[f][pc] = i
	}
}

func (s *Session) PointIndex(p Position) int {
	for i, b := range s.Points {
		if b.Position == p || (b.File == p.File && b.Line == p.Line && (p.Column == 0 || b.Column == 0) && s.sameStatement(p, b.Position)) {
			return i
		}
	}
	return -1
}

func (s *Session) hasSource(file string, hash [32]byte) bool {
	for _, m := range s.program {
		for i := range m.Functions {
			f := &m.Functions[i]
			if f.File == file && f.Symbols.SourceHash() == hash {
				return true
			}
		}
	}
	return false
}

func (s *Session) Toggle(p Position) {
	s.ToggleSource(p, [32]byte{})
}

func (s *Session) ToggleSource(p Position, source [32]byte) {
	if i := s.PointIndex(p); i >= 0 {
		s.Points = append(s.Points[:i], s.Points[i+1:]...)
		s.rebind()
		return
	}
	if len(s.Points) >= 512 {
		return
	}
	s.Points = append(s.Points, Breakpoint{Position: p, Source: source})
	s.rebind()
}

func (s *Session) Configure(i int, b Breakpoint) error {
	if i < 0 || i >= len(s.Points) || b.Position != s.Points[i].Position {
		return errors.New("unknown breakpoint")
	}
	if len(b.Condition) > 256 || len(b.Log) > 512 {
		return errors.New("breakpoint text exceeds limit")
	}
	prev := s.Points[i]
	b.Source, b.Anchor, b.Moved, b.Hits = prev.Source, prev.Anchor, prev.Moved, prev.Hits
	s.Points[i] = b
	s.rebind()
	return nil
}

func (s *Session) CanRunTo(target Position, source [32]byte) bool {
	if !s.Waiting() || s.current.Generation != s.Generation {
		return false
	}
	fn, _ := locate(target, s.program)
	return fn != nil && fn.Symbols.Source != nil && fn.Symbols.SourceHash() == source
}

func hasStatements(modules []*bytecode.Module) bool {
	for _, m := range modules {
		for i := range m.Functions {
			if sym := m.Functions[i].Symbols; sym != nil && len(sym.Points) > 0 {
				return true
			}
		}
	}
	return false
}

func (s *Session) HasSymbols() bool { return s.symbols }
func (s *Session) Loaded() bool     { return !s.indexOnly && s.HasSymbols() }

func (s *Session) Active() bool {
	return !s.indexOnly && (s.current != nil || s.CanCancelStep() || s.pause || s.BreakOnFault || s.FilterBound() || len(s.bound) != 0)
}

func (s *Session) Pause() {
	if !s.indexOnly && s.current == nil {
		s.pause = true
	}
}
func (s *Session) Stopped() *Stop          { return s.current }
func (s *Session) Waiting() bool           { return s.current != nil && !s.pending }
func (s *Session) WaitTime() time.Duration { return s.owner.wait }

// Resume queues exactly one command for the Play owner, never running game code in a UI callback.
func (s *Session) Resume(id uint64, cmd Command, frame int, target Position) error {
	if !s.Waiting() || s.current.ID != id || s.current.Generation != s.Generation {
		return errors.New("stale script stop")
	}
	st := s.current
	if frame < 0 || frame >= len(st.Stack) || cmd > ToCursor {
		return errors.New("invalid command or frame")
	}
	if cmd == ToCursor {
		if f, _ := locate(target, s.program); f == nil {
			return errors.New("no executable statement at cursor")
		}
	}
	if cmd == Continue && s.Following() {
		s.pending = true
		return nil
	}
	s.CancelStep()
	if cmd == ToCursor {
		s.target = target
	}
	if cmd == Over || cmd == Into {
		s.follow = st.Stack[frame].Coroutine
	}
	s.step, s.pending = cmd, true
	s.depth = len(st.Stack) - frame
	s.call = st.Stack[frame].Call
	s.root = st.Stack[len(st.Stack)-1].Call
	return nil
}

func (s *Session) Cancel() {
	if s.current != nil {
		s.owner.cancel()
	}
	s.clear()
	s.pause = false
	s.program = nil
	s.symbols = false
	s.indexFilter()
	s.bound = nil
	for i := range s.Points {
		s.Points[i].Bound = false
		s.Points[i].Hits = 0
	}
}

func (s *Session) clear() {
	s.pending = false
	s.current = nil
	s.CancelStep()
}

// DriveAt copies the suspended world's counters before returning control to the editor.
func (s *Session) DriveAt(m *vm.Machine, clock interface {
	Tick() uint64
	Updates() uint64
}, run func()) {
	s.Drive(m, run)
	if st := s.current; st != nil && st.Time == nil {
		st.Time = &StopTime{Tick: clock.Tick(), Updates: clock.Updates()}
	}
}

// Drive starts at most one game frame, or finishes the old one without consuming a new dt.
func (s *Session) Drive(m *vm.Machine, run func()) {
	if s.current != nil {
		if !s.pending {
			return
		}
		s.current, s.pending = nil, false
		s.owner.resume()
	} else if !s.Active() {
		s.owner.wait = 0
		run()
		return
	} else {
		s.logs = 0
		clear(s.entered)
		s.owner.run(m, s.probe, run)
	}
	if s.Following() {
		if state, ok := m.CoState(s.follow); ok && state == vm.CoSuspended {
			s.wait, _ = m.WaitingFor(s.follow)
			if s.suspended == nil {
				if site, locals, ok := m.SuspendedSite(s.follow); ok {
					s.suspended = &Frame{CallSite: site, Variables: locals}
				}
			}
			return
		}
	}
	if s.Following() && m.CoroutineDepth(s.follow) == 0 {
		s.endStep(StepOrphaned)
	}
	// A cursor target is a temporary source breakpoint and may belong to a later tick.
	if s.owner.next == nil && s.step != ToCursor {
		if s.step == Out || s.step == Into || s.step == Over {
			s.endStep(StepReturned)
		}
		s.clear()
	}
}

func (s *Session) probe(m *vm.Machine, f *bytecode.Function, pc int, fault *vm.Fault) {
	reason, detail := "", ""
	matched := s.filter.Kind != "" && s.matchFilter(m, f, pc, fault)
	if fault != nil {
		if !s.BreakOnFault && !matched {
			return
		}
		reason, detail = "fault", fault.Error()
	} else {
		pos, ok := f.Symbols.At(pc)
		if (!ok || pos.PC != pc) && !matched {
			return
		}
		switch {
		case matched:
			reason, detail = s.filter.Kind, s.filter.Name
		case s.pause:
			reason = "pause"
		case s.reachesStep(m):
			reason = "step"
			s.CancelStep()
		case s.step == ToCursor && s.target.File == f.File && s.target.Line == pos.Line && (s.target.Column == 0 || s.target.Column == pos.Column):
			reason = "cursor"
		}
		if i, ok := s.bound[f][pc]; ok {
			b := &s.Points[i]
			b.Hits++
			if b.Every < 2 || b.Hits%b.Every == 0 {
				hit, err := s.match(b, m, pc)
				if err != nil {
					reason, detail = "condition", err.Error()
				} else if hit {
					reason = "breakpoint"
				}
			}
		}
	}
	if reason == "" {
		return
	}
	if s.step == ToCursor {
		s.CancelStep()
	}
	s.pause = false
	s.serial++
	st := &Stop{ID: s.serial, Generation: s.Generation, Reason: reason, Detail: detail, Remaining: m.Remaining()}
	for i := range m.Depth() {
		site, ok := m.Site(i, pc)
		if !ok {
			return
		}
		st.Stack = append(st.Stack, Frame{CallSite: site, Variables: m.Variables(i, site.PC), Node: m.DebugOwner(i)})
	}
	s.Selected = 0
	s.current = st
	s.machine = m
	defer func() { s.machine = nil }()
	s.owner.pause(m)
}

// Statement resolves a caret inside a statement to the closest preceding start on its line.
func (s *Session) Statement(p Position) Position {
	return s.SourceStatement(p, [32]byte{})
}

func (s *Session) SourceStatement(p Position, hash [32]byte) Position {
	best := 0
	for _, m := range s.program {
		for i := range m.Functions {
			f := &m.Functions[i]
			if f.File != p.File || f.Symbols == nil || hash != [32]byte{} && f.Symbols.SourceHash() != hash {
				continue
			}
			for _, pt := range f.Symbols.Points {
				if pt.Line == p.Line && pt.Column <= p.Column && pt.Column > best {
					best = pt.Column
				}
			}
		}
	}
	p.Column = best
	return p
}

func (s *Session) sameStatement(a, b Position) bool {
	f, i := locate(a, s.program)
	g, j := locate(b, s.program)
	return f != nil && f == g && i == j
}

func (s *Session) Rename(oldPath, newPath string) {
	for i := range s.Points {
		b := &s.Points[i]
		if b.File == oldPath || strings.HasPrefix(b.File, oldPath+"/") {
			b.File = newPath + strings.TrimPrefix(b.File, oldPath)
		}
	}
	s.rebind()
}

func (s *Session) SetPoints(list []Breakpoint) {
	s.Points = nil
	seen := make(map[Position]bool)
	for _, p := range list {
		if len(s.Points) >= 512 {
			break
		}
		if seen[p.Position] || len(p.Condition) > 256 || len(p.Log) > 512 {
			continue
		}
		seen[p.Position] = true
		s.Points = append(s.Points, p)
	}
	s.rebind()
}

// Source returns only the immutable source of a live stop in the matching program.
func (s *Session) Source(id uint64, index int) (string, error) {
	if !s.Waiting() || s.current.ID != id || s.current.Generation != s.Generation || index < 0 || index >= len(s.current.Stack) {
		return "", errors.New("stale script stop")
	}
	f := s.current.Stack[index]
	for _, mod := range s.program {
		for i := range mod.Functions {
			fn := &mod.Functions[i]
			if fn.File == f.File && fn.Symbols != nil && fn.Symbols.Source != nil && fn.Symbols.SourceHash() == f.SourceHash {
				return fn.Symbols.Source.Text, nil
			}
		}
	}
	return "", errors.New("no matching source available")
}

package vm

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/script/bytecode"
)

// Probe only borrows the running machine for the duration of the callback.
type Probe func(*Machine, *bytecode.Function, int, *Fault)

type cancelExecution struct{}

func IsCancellation(v any) bool {
	_, ok := v.(cancelExecution)
	return ok
}

// CancelExecution unwinds a suspended owner whose whole world is being discarded.
func (m *Machine) CancelExecution() {
	m.unwind(0)
	m.fault = nil
	panic(cancelExecution{})
}

func (m *Machine) Depth() int { return len(m.frames) }

func (m *Machine) Remaining() uint64 { return m.left }

// DebugOwner resolves an authored identity at the stop, never exposing a reusable slot as a node ID.
func (m *Machine) DebugOwner(index int) string {
	if index < 0 || index >= m.Depth() {
		return ""
	}
	id := m.frames[m.Depth()-1-index].owner
	if r, ok := m.Comps.(interface {
		InstanceNodeID(InstanceID) (ids.NodeID, bool)
	}); ok && id != NoInstance {
		if node, live := r.InstanceNodeID(id); live && !node.IsZero() {
			return node.String()
		}
	}
	return ""
}

type CallSite struct {
	Function, File string
	Call           uint64
	Point          bytecode.Point
	SourceHash     [32]byte
	PC, Line       int
	Owner          InstanceID
	Coroutine      CoHandle
	Host           string
}

// Site uses the pending PC for the leaf and the call instruction for its parents.
func (m *Machine) Site(index, pending int) (CallSite, bool) {
	if index < 0 || index >= len(m.frames) {
		return CallSite{}, false
	}
	fr := m.frames[len(m.frames)-1-index]
	pc := pending
	if index != 0 {
		pc = fr.pc - 1
	}
	if pc < 0 || pc >= len(fr.f.code) {
		return CallSite{}, false
	}
	out := CallSite{Function: fr.f.Name, File: fr.f.File, PC: pc, Line: fr.f.src.Line(pc), Owner: fr.owner}
	out.Call = m.CallID(len(m.frames) - index)
	if syms := fr.f.src.Symbols; syms != nil {
		out.SourceHash = syms.SourceHash()
		if pos, ok := syms.At(pc); ok {
			out.Point = pos
			out.Line = pos.Line
		}
	}
	if fr.co != 0 {
		out.Coroutine = CoHandle{Index: fr.co - 1, Gen: m.cos[fr.co-1].gen}
	}
	if index == 0 && m.fault == nil {
		out.Host = pendingHost(fr.f, pc, out.Point.EndPC)
	} else if in := fr.f.code[pc]; in.Op() == bytecode.CALLH {
		out.Host = fr.f.mod.src.Imports[in.Bx()].Name
	}
	return out, true
}

// Stop at a branch or a script call so an untaken path cannot label the current frame.
func pendingHost(f *Func, pc, end int) string {
	for _, in := range f.code[pc:min(len(f.code), max(pc+1, end))] {
		switch in.Op() {
		case bytecode.CALLH:
			return f.mod.src.Imports[in.Bx()].Name
		case bytecode.JMP, bytecode.JMPIF, bytecode.JMPNOT, bytecode.CALL, bytecode.CALLX, bytecode.CALLR, bytecode.EMIT, bytecode.START, bytecode.RET, bytecode.YIELD, bytecode.FAULT:
			return ""
		}
	}
	return ""
}

// CallID counts from the outermost activation, even for recursive calls at the same PC.
func (m *Machine) CallID(depth int) uint64 {
	if depth <= 0 || depth > len(m.frames) || depth > len(m.callIDs) {
		return 0
	}
	return m.callIDs[depth-1]
}

// CoroutineDepth matches the live generation, including under a nested callback.
func (m *Machine) CoroutineDepth(h CoHandle) int {
	if m.co(h) == nil {
		return 0
	}
	for i := len(m.frames) - 1; i >= 0; i-- {
		if m.frames[i].co == h.Index+1 {
			return i + 1
		}
	}
	return 0
}

type WaitInfo struct {
	Kind                     WaitKind
	Ticks                    uint64
	Seconds                  float64
	Target                   CoHandle
	ExternalType, ExternalID uint64
}

func (m *Machine) WaitingFor(h CoHandle) (WaitInfo, bool) {
	s, ok := m.Co.(interface {
		WaitingFor(CoHandle) (WaitInfo, bool)
	})
	if !ok || m.co(h) == nil {
		return WaitInfo{}, false
	}
	return s.WaitingFor(h)
}

func (m *Machine) markCall(depth int) {
	if len(m.callIDs) <= depth {
		m.callIDs = append(m.callIDs, make([]uint64, depth+1-len(m.callIDs))...)
	}
	m.callIDs[depth] = m.stats.Calls
}

package debugger

import (
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/vm"
)

// Filter describes one stop condition. A NodeID restricts it to a specific owner.
type Filter struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Node string `json:"node,omitempty"`
}

var faultCodes = [...]string{vm.CodeBudget, vm.CodeNativePanic, vm.CodeCallDepth, vm.CodeNil, vm.CodeIndex, vm.CodeDivZero, vm.CodeBadHandle, vm.CodeExplicit, vm.CodeLink, vm.CodeHost}

func (s *Session) Filter() Filter { return s.filter }

func (s *Session) SetFilter(f Filter) error {
	if f != (Filter{}) {
		switch f.Kind {
		case "function", "signal", "event", "fault":
		default:
			return errors.New("expected function, signal, event or fault")
		}
		if len(f.Name) == 0 || len(f.Name) > 256 || !utf8.ValidString(f.Name) || strings.ContainsAny(f.Name, " \t\n\r\x00") {
			return errors.New("expected a name of up to 256 bytes")
		}
		if f.Kind == "fault" && !slices.Contains(faultCodes[:], f.Name) {
			return errors.New("unknown VM fault code")
		}
		if f.Node != "" {
			if len(f.Node) != 32 || f.Node == "00000000000000000000000000000000" {
				return errors.New("invalid owner ID")
			}
			if _, err := hex.DecodeString(f.Node); err != nil {
				return errors.New("invalid owner ID")
			}
			f.Node = strings.ToLower(f.Node)
		}
	}
	s.filter = f
	s.indexFilter()
	return nil
}

// FilterOptions lists loaded entry points and emitted signals once per name.
func (s *Session) FilterOptions() []Filter {
	seen := make(map[Filter]bool)
	var options []Filter
	s.eachTrigger("", func(q Filter, _ *bytecode.Function, _ int) {
		if !seen[q] {
			options = append(options, q)
			seen[q] = true
		}
	})
	for _, code := range faultCodes {
		options = append(options, Filter{Kind: "fault", Name: code})
	}
	return options
}

func (s *Session) eachTrigger(kind string, visit func(Filter, *bytecode.Function, int)) {
	for _, mod := range s.program {
		for i := range mod.Functions {
			f := &mod.Functions[i]
			if f.Symbols == nil || len(f.Symbols.Points) == 0 {
				continue
			}
			first := f.Symbols.Points[0].PC
			if kind == "" || kind == "function" {
				visit(Filter{Kind: "function", Name: f.Name}, f, first)
			}
			if f.Script < 0 || int(f.Script) >= len(mod.Scripts) {
				continue
			}
			def := &mod.Scripts[f.Script]
			if kind == "" || kind == "event" {
				for _, ev := range def.Events {
					if int(ev.Func) == i {
						visit(Filter{Kind: "event", Name: ev.Name}, f, first)
					}
				}
			}
			if (kind == "" || kind == "signal") && len(def.Signals) > 0 {
				for pc, in := range f.Code {
					if in.Op() == bytecode.EMIT && int(in.Bx()) < len(def.Signals) {
						visit(Filter{Kind: "signal", Name: def.Signals[in.Bx()].Name}, f, pc)
					}
				}
			}
		}
	}
}

// Rebuild only when the program or the requested filter changes.
func (s *Session) indexFilter() {
	s.triggers = nil
	s.entered = nil
	q := s.filter
	if q.Kind == "" || q.Kind == "fault" {
		return
	}
	s.eachTrigger(q.Kind, func(item Filter, f *bytecode.Function, pc int) {
		if item.Name == q.Name {
			s.trigger(f, pc)
		}
	})
}

func (s *Session) trigger(f *bytecode.Function, pc int) {
	if s.triggers == nil {
		s.triggers = make(map[*bytecode.Function]map[int]bool)
	}
	if s.triggers[f] == nil {
		s.triggers[f] = make(map[int]bool)
	}
	s.triggers[f][pc] = true
}

func (s *Session) FilterBound() bool { return len(s.triggers) > 0 || s.filter.Kind == "fault" }

func (s *Session) matchFilter(m *vm.Machine, f *bytecode.Function, pc int, fault *vm.Fault) bool {
	q := s.filter
	if fault != nil {
		if q.Kind != "fault" || q.Name != fault.Code {
			return false
		}
	} else {
		if !s.triggers[f][pc] {
			return false
		}
		if q.Kind != "signal" {
			depth := m.Depth()
			if depth > len(s.entered) {
				s.entered = append(s.entered, make([]uint64, depth-len(s.entered))...)
			}
			call := m.CallID(depth)
			if s.entered[depth-1] == call {
				return false
			}
			s.entered[depth-1] = call
		}
	}
	return q.Node == "" || m.DebugOwner(0) == q.Node
}

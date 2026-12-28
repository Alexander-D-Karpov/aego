package vm

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/script/bytecode"
)

const MaxInspectItems = 64

type Variable struct {
	Name, Type, Text string
	Depth, Children  int
	Field, Truncated bool
}

func (v Variable) IsNodeReference() bool {
	return v.Type == "NodeRef" || strings.HasPrefix(v.Type, "ComponentRef<") || strings.HasPrefix(v.Type, "ScriptRef<")
}

func (v Variable) IsAssetReference() bool {
	return strings.HasPrefix(v.Type, "AssetRef<") && strings.HasSuffix(v.Type, ">")
}

func (v Variable) IsReference() bool {
	return v.IsNodeReference() || v.IsAssetReference() || strings.HasPrefix(v.Type, "Handle<") || v.Type == "Coroutine" || v.Type == "Connection"
}

type slotView struct {
	name, typ string
	data      []Value
	depth     int
	field     bool
}

func slots(fr *frame, regs []Value, pc int, visit func(slotView) bool) {
	if s := fr.f.src.Symbols; s != nil {
		for i := len(s.Locals) - 1; i >= 0; i-- {
			l := s.Locals[i]
			if l.Start <= pc && pc < l.End && l.Reg >= 0 && l.Reg < fr.f.Regs {
				if !visit(slotView{l.Name, l.Type, regs[l.Reg:], l.Depth, false}) {
					return
				}
			}
		}
	}
	if fr.f.Script >= 0 {
		for _, f := range fr.f.mod.src.Scripts[fr.f.Script].Fields {
			if int(f.Slot) < len(fr.self) && !visit(slotView{f.Name, f.Type, fr.self[f.Slot:], 0, true}) {
				return
			}
		}
	}
}

var lanes = map[string]string{"Vec2": "XY", "Vec3": "XYZ", "Vec4": "XYZW", "Color": "RGBA"}

func (mod *Module) inspectionLayout(typ string) *bytecode.StructDef {
	name := strings.TrimPrefix(typ, "struct:")
	if def := mod.src.Struct(name); def != nil {
		return def
	}
	return mod.importedLayout(name)
}

func (m *Machine) variable(fr *frame, v slotView) Variable {
	val := v.data[0]
	out := Variable{Name: v.name, Type: v.typ, Field: v.field, Depth: v.depth, Text: m.describe(v.typ, val), Truncated: m.truncated(v.typ, val)}
	if strings.HasPrefix(v.typ, "[]") {
		out.Children = val.Len()
	} else if names := lanes[v.typ]; names != "" {
		out.Children = len(names)
	} else if def := fr.f.mod.inspectionLayout(v.typ); def != nil {
		out.Children = len(def.Fields)
		out.Text = "<" + strings.TrimPrefix(v.typ, "struct:") + ">"
	}
	return out
}

func (m *Machine) Variables(index, pc int) []Variable {
	if index < 0 || index >= len(m.frames) {
		return nil
	}
	fr := &m.frames[len(m.frames)-index-1]
	return m.variables(fr, m.stack[fr.base:fr.base+fr.f.Regs], pc)
}

func (m *Machine) variables(fr *frame, regs []Value, pc int) []Variable {
	var out []Variable
	// Slots are visited inside-out. Expose the same lexical binding as Watch.
	seen := map[string]bool{}
	slots(fr, regs, pc, func(v slotView) bool {
		if !v.field {
			if seen[v.name] {
				return true
			}
			seen[v.name] = true
		}
		out = append(out, m.variable(fr, v))
		return len(out) < 256
	})
	return out
}

const MaxInspectDepth = 12

// inspectSlot walks stored fields and slice offsets only. It never dereferences a host handle.
func (m *Machine) inspectSlot(index, pc int, path string) (*frame, slotView, error) {
	var slot slotView
	if index < 0 || index >= len(m.frames) || len(path) > 256 {
		return nil, slot, errors.New("invalid inspection path")
	}
	fr := &m.frames[len(m.frames)-index-1]
	rest, field := strings.CutPrefix(path, "self.")
	key, tail := splitMember(rest)
	slots(fr, m.stack[fr.base:fr.base+fr.f.Regs], pc, func(v slotView) bool {
		if v.name != key || field != v.field {
			return true
		}
		slot = v
		return false
	})
	if slot.data == nil {
		return nil, slot, fmt.Errorf("%s is out of scope", key)
	}
	for depth := 0; tail != ""; depth++ {
		if depth >= MaxInspectDepth {
			return nil, slot, errors.New("inspection path too deep")
		}
		i := -1
		if tail[0] == '[' {
			if !strings.HasPrefix(slot.typ, "[]") {
				return nil, slot, errors.New("expected a slice")
			}
			number, next, found := strings.Cut(tail[1:], "]")
			n, err := strconv.ParseUint(number, 10, 31)
			if !found || err != nil {
				return nil, slot, errors.New("invalid index")
			}
			i, tail = int(n), next
		} else if tail[0] == '.' {
			var part string
			part, tail = splitMember(tail[1:])
			if names := lanes[slot.typ]; names != "" && len(part) == 1 {
				i = strings.IndexByte(names, part[0])
			} else if def := fr.f.mod.inspectionLayout(slot.typ); def != nil {
				for k := range def.Fields {
					if def.Fields[k].Name == part {
						i = k
						break
					}
				}
			}
		}
		if i < 0 {
			return nil, slot, fmt.Errorf("%s is not an available field", path)
		}
		var err error
		slot, err = m.inspectChild(fr, slot, i)
		if err != nil {
			return nil, slot, err
		}
	}
	return fr, slot, nil
}

func splitMember(path string) (string, string) {
	if i := strings.IndexAny(path, ".["); i >= 0 {
		return path[:i], path[i:]
	}
	return path, ""
}

func (m *Machine) inspectChild(fr *frame, slot slotView, i int) (slotView, error) {
	val := slot.data[0]
	switch {
	case strings.HasPrefix(slot.typ, "[]"):
		if i < 0 || i >= val.Len() {
			return slotView{}, fmt.Errorf("%s index %d outside [0,%d)", slot.name, i, val.Len())
		}
		data, width, ok := m.SliceData(val)
		if !ok || width < 1 || val.Len() > len(data)/width {
			return slotView{}, errors.New("invalid slice")
		}
		return slotView{name: "[" + strconv.Itoa(i) + "]", typ: slot.typ[2:], data: data[i*width : (i+1)*width]}, nil
	case lanes[slot.typ] != "":
		names := lanes[slot.typ]
		if i >= 0 && i < len(names) {
			return slotView{name: names[i : i+1], typ: "float", data: []Value{Float(val.Lane(i))}}, nil
		}
	default:
		if def := fr.f.mod.inspectionLayout(slot.typ); def != nil && i >= 0 && i < len(def.Fields) {
			f := def.Fields[i]
			start, end := int(f.Slot), int(f.Slot)+int(f.Slots)
			if end > start && end <= len(slot.data) {
				return slotView{name: f.Name, typ: f.Type, data: slot.data[start:end]}, nil
			}
		}
	}
	return slotView{}, errors.New("invalid field layout")
}

// InspectAsset copies the two ABI words of an AssetRef, including a valid empty reference.
func (m *Machine) InspectAsset(index, pc int, path string) (ids.AssetID, bool) {
	_, slot, err := m.inspectSlot(index, pc, path)
	if err != nil || len(slot.data) == 0 || !(Variable{Type: slot.typ}).IsAssetReference() {
		return ids.AssetID{}, false
	}
	v := slot.data[0]
	return ids.AssetID{Hi: v.A, Lo: v.B}, true
}

func (m *Machine) FrameScript(index int) string {
	if index < 0 || index >= len(m.frames) {
		return ""
	}
	f := m.frames[len(m.frames)-1-index].f
	if f.Script < 0 {
		return ""
	}
	return f.mod.src.Scripts[f.Script].FullName
}

// InspectNode keeps VM handles on the owner thread and returns only a live scene identity.
func (m *Machine) InspectNode(index, pc int, path string) (ids.NodeID, bool) {
	resolver, ok := m.Comps.(interface {
		DebugReference(string, Value) (ids.NodeID, bool)
	})
	if !ok {
		return ids.NodeID{}, false
	}
	_, slot, err := m.inspectSlot(index, pc, path)
	if err != nil || len(slot.data) == 0 {
		return ids.NodeID{}, false
	}
	return resolver.DebugReference(slot.typ, slot.data[0])
}

// InspectValue copies a single value so Watch can read fields beyond the first visible page.
func (m *Machine) InspectValue(index, pc int, path string) (Variable, error) {
	fr, slot, err := m.inspectSlot(index, pc, path)
	if err != nil {
		return Variable{}, err
	}
	return m.variable(fr, slot), nil
}

func (m *Machine) Inspect(index, pc int, name string, offset, count int) ([]Variable, error) {
	if offset < 0 || count < 1 || count > MaxInspectItems {
		return nil, errors.New("invalid inspection range")
	}
	fr, slot, err := m.inspectSlot(index, pc, name)
	if err != nil {
		return nil, err
	}
	total := m.variable(fr, slot).Children
	if offset >= total {
		return nil, fmt.Errorf("%s index %d outside [0,%d)", name, offset, total)
	}
	n := min(total-offset, count)
	out := make([]Variable, 0, n)
	for i := offset; i < offset+n; i++ {
		child, err := m.inspectChild(fr, slot, i)
		if err != nil {
			return nil, err
		}
		out = append(out, m.variable(fr, child))
	}
	return out, nil
}

// SuspendedSite reads the saved register file at yield without entering the host or changing the VM stack.
func (m *Machine) SuspendedSite(h CoHandle) (CallSite, []Variable, bool) {
	c := m.co(h)
	if c == nil || c.canceled || c.state != CoSuspended || c.pc <= 0 || c.fn.src.Symbols == nil {
		return CallSite{}, nil, false
	}
	pc := c.pc - 1
	pt, ok := c.fn.src.Symbols.At(pc)
	if !ok {
		return CallSite{}, nil, false
	}
	site := CallSite{File: c.fn.File, Function: c.fn.Name, Point: pt, SourceHash: c.fn.src.Symbols.SourceHash(), PC: pc, Line: pt.Line, Owner: c.owner, Coroutine: h}
	return site, m.variables(&frame{f: c.fn}, c.regs, pc), true
}

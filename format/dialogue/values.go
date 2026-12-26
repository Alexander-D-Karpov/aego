package dialogue

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

const (
	MaxVariables  = 128
	MaxFrames     = 16
	MaxString     = 1024
	MaxConditions = 8192
)

// Facts belongs to the host. ApplyFacts must publish all supplied changes together or reject them.
type Facts interface {
	Global(string) (aetext.Value, bool)
	ApplyFacts([]aetext.Field) error
}

type variable struct {
	name, scope, kind string
	choices           []string
	initial           aetext.Value
	optional          bool
}

func factName(name string) bool {
	if !validID(name) || strings.Contains(name, "-") {
		return false
	}
	c := name[0]
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func (v *variable) key(player int) string {
	if v.scope == "player" {
		return "player." + string(rune('0'+player)) + "." + v.name
	}
	return v.name
}

func (v *variable) check(x aetext.Value) (aetext.Value, error) {
	switch v.kind {
	case "bool":
		if x.Kind == aetext.VBool {
			return aetext.Bool(x.Bool), nil
		}
	case "int":
		if x.Kind == aetext.VInt {
			return aetext.Int(x.Int), nil
		}
	case "float":
		if (x.Kind == aetext.VFloat || x.Kind == aetext.VInt) && math.Abs(x.AsFloat()) <= math.MaxFloat32 {
			return aetext.Float32(float32(x.AsFloat())), nil
		}
	case "string":
		if x.Kind == aetext.VString && len(x.Str) <= MaxString && utf8.ValidString(x.Str) {
			return aetext.String(x.Str), nil
		}
	case "enum":
		if x.Kind == aetext.VString && slices.Contains(v.choices, x.Str) {
			return aetext.String(x.Str), nil
		}
	case "ref":
		if x.Kind == aetext.VString {
			if v.optional && x.Str == "" {
				return aetext.String(""), nil
			}
			if id, err := ids.ParseNodeID(x.Str); err == nil && !id.IsZero() {
				return aetext.String(id.String()), nil
			}
		}
	}
	return aetext.Value{}, fmt.Errorf("variable %q needs a valid %s", v.name, v.kind)
}

func (g *Graph) declarations(root *aetext.Node) error {
	values, ok := root.Field("variables")
	if !ok {
		return nil
	}
	if values.Kind != aetext.VList || len(values.List) > MaxVariables {
		return fmt.Errorf("expected up to %d variables", MaxVariables)
	}
	g.vars = make(map[string]int, len(values.List))
	for _, v := range values.List {
		if v.Kind != aetext.VStruct {
			return fmt.Errorf("expected a variable declaration")
		}
		n := &aetext.Node{Head: "variable", Fields: v.Obj}
		if err := checkFields(n, false, "name", "type", "scope", "default", "members", "optional"); err != nil {
			return err
		}
		x := variable{name: stringField(n, "name"), scope: stringField(n, "scope"), kind: stringField(n, "type")}
		if !factName(x.name) || strings.HasPrefix(x.name, "player.") {
			return fmt.Errorf("invalid variable name %q", x.name)
		}
		if _, ok := g.vars[x.name]; ok {
			return fmt.Errorf("duplicate variable %q", x.name)
		}
		switch x.scope {
		case "global", "player", "session", "local", "parameter":
		default:
			return fmt.Errorf("variable %q has unknown scope %q", x.name, x.scope)
		}
		if optional, ok := n.Field("optional"); ok {
			if optional.Kind != aetext.VBool || x.kind != "ref" {
				return fmt.Errorf("expected optional boolean on reference %q", x.name)
			}
			x.optional = optional.Bool
		}
		if members, ok := n.Field("members"); ok {
			if x.kind != "enum" || members.Kind != aetext.VList || len(members.List) > 64 {
				return fmt.Errorf("expected up to 64 enum members for %q", x.name)
			}
			for _, m := range members.List {
				if m.Kind != aetext.VString || !validID(m.Str) || slices.Contains(x.choices, m.Str) {
					return fmt.Errorf("invalid enum member in %q", x.name)
				}
				x.choices = append(x.choices, m.Str)
			}
		}
		init, _ := n.Field("default")
		var err error
		x.initial, err = x.check(init)
		if err != nil {
			return err
		}
		g.vars[x.name] = len(g.variables)
		g.variables = append(g.variables, x)
	}
	return nil
}

func (g *Graph) slot(name string) (int, error) {
	if i, ok := g.vars[name]; ok {
		return i, nil
	}
	return 0, fmt.Errorf("unknown variable %q", name)
}

// Operands are checked once when compiling a graph. Only an int can widen to a float.
type operand struct {
	value aetext.Value
	from  int
}

func (g *Graph) operandFor(slot int, v aetext.Value) (operand, error) {
	x := &g.variables[slot]
	if v.Kind == aetext.VStruct && len(v.Obj) == 1 && v.Obj[0].Name == "from" && v.Obj[0].Value.Kind == aetext.VString {
		j, err := g.slot(v.Obj[0].Value.Str)
		if err != nil {
			return operand{}, err
		}
		y := &g.variables[j]
		if (x.kind != y.kind && !(x.kind == "float" && y.kind == "int")) || !slices.Equal(x.choices, y.choices) || y.optional && !x.optional {
			return operand{}, fmt.Errorf("cannot assign %s to %s", y.name, x.name)
		}
		return operand{from: j}, nil
	}
	literal, err := x.check(v)
	return operand{value: literal, from: -1}, err
}

func (r *Run) read(slot int) (aetext.Value, error) {
	v := &r.graph.variables[slot]
	if v.scope != "global" && v.scope != "player" {
		return r.state.Values[slot].Value, nil
	}
	key := v.key(r.state.Player)
	if change, ok := r.pending.Field(key); ok {
		return change, nil
	}
	if r.facts != nil {
		if value, ok := r.facts.Global(key); ok {
			return v.check(value)
		}
	}
	return v.initial, nil
}

func (r *Run) argument(target int, o operand) (aetext.Value, error) {
	if o.from < 0 {
		return o.value, nil
	}
	v, err := r.read(o.from)
	if err != nil {
		return aetext.Value{}, err
	}
	return r.graph.variables[target].check(v)
}
func (r *Run) set(slot int, value aetext.Value) error {
	v := &r.graph.variables[slot]
	if r.trace != nil && r.trace.record != nil {
		before, err := r.read(slot)
		if err != nil {
			return err
		}
		r.trace.record.change(aetext.Field{Name: v.name, Value: before}, value)
	}
	if v.scope == "global" || v.scope == "player" {
		if r.facts == nil {
			return fmt.Errorf("cannot write %q without fact storage", v.name)
		}
		r.pending.SetField(v.key(r.state.Player), value)
	} else {
		r.state.Values[slot].Value = value
	}
	return nil
}

func (r *Run) write(n *node) error {
	v, err := r.argument(n.slot, n.value)
	if err != nil {
		return err
	}
	if n.kind == "add" {
		old, err := r.read(n.slot)
		if err != nil {
			return err
		}
		if old.Kind == aetext.VInt {
			if v.Int > 0 && old.Int > math.MaxInt64-v.Int || v.Int < 0 && old.Int < math.MinInt64-v.Int {
				return fmt.Errorf("integer overflow in %q", n.id)
			}
			v.Int += old.Int
		} else {
			v = aetext.Float32(float32(old.Float) + float32(v.Float))
			if math.IsInf(v.Float, 0) {
				return fmt.Errorf("float overflow in %q", n.id)
			}
		}
	}
	return r.set(n.slot, v)
}

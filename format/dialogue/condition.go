package dialogue

import (
	"cmp"
	"fmt"

	"go.akarpov.ru/aego/format/aetext"
)

type condition struct {
	op    string
	name  string
	slot  int
	test  operand
	parts []condition
}

func (c *compiler) condition(v aetext.Value, depth int) (condition, error) {
	c.conditions++
	if c.conditions > MaxConditions || depth > 12 || v.Kind != aetext.VStruct {
		return condition{}, fmt.Errorf("invalid or excessive condition")
	}
	n := &aetext.Node{Head: "condition", Fields: v.Obj}
	var out condition
	if len(v.Obj) == 1 {
		f := v.Obj[0]
		out.op = f.Name
		switch out.op {
		case "visited":
			out.name = stringField(n, "visited")
			if _, ok := c.graph.index[out.name]; !ok {
				return out, fmt.Errorf("unknown visited node %q", out.name)
			}
			return out, nil
		case "all", "any", "not":
			inputs := f.Value.List
			if f.Name == "not" {
				inputs = []aetext.Value{f.Value}
			} else if f.Value.Kind != aetext.VList || len(inputs) == 0 || len(inputs) > 64 {
				return out, fmt.Errorf("%s requires 1..64 conditions", f.Name)
			}
			for _, input := range inputs {
				sub, err := c.condition(input, depth+1)
				if err != nil {
					return out, err
				}
				out.parts = append(out.parts, sub)
			}
			return out, nil
		}
	}
	if err := checkFields(n, false, "var", "op", "value"); err != nil {
		return out, err
	}
	out.name = stringField(n, "var")
	slot, err := c.graph.slot(out.name)
	if err != nil {
		return out, err
	}
	out.slot = slot
	out.op = stringField(n, "op")
	switch out.op {
	case "eq", "ne":
	case "lt", "le", "gt", "ge":
		if kind := c.graph.variables[slot].kind; kind != "int" && kind != "float" {
			return out, fmt.Errorf("ordered comparison needs a number in %q", out.name)
		}
	default:
		return out, fmt.Errorf("invalid comparison for %q", out.name)
	}
	value, _ := n.Field("value")
	out.test, err = c.graph.operandFor(slot, value)
	return out, err
}

func compare(a, b aetext.Value) int {
	switch a.Kind {
	case aetext.VBool:
		if a.Bool == b.Bool {
			return 0
		}
		return 1
	case aetext.VInt:
		return cmp.Compare(a.Int, b.Int)
	case aetext.VFloat:
		return cmp.Compare(a.Float, b.Float)
	default:
		return cmp.Compare(a.Str, b.Str)
	}
}

func (r *Run) evaluate(cond *condition) (bool, error) {
	r.budget--
	if r.budget < 0 {
		return false, fmt.Errorf("condition budget exceeded")
	}
	switch cond.op {
	case "":
		return true, nil
	case "visited":
		i, ok := r.graph.index[cond.name]
		return ok && r.seen.contains(i), nil
	case "all", "any":
		all := cond.op == "all"
		for i := range cond.parts {
			yes, err := r.evaluate(&cond.parts[i])
			if err != nil || yes != all {
				return yes, err
			}
		}
		return all, nil
	case "not":
		yes, err := r.evaluate(&cond.parts[0])
		return !yes, err
	}
	a, err := r.read(cond.slot)
	if err != nil {
		return false, err
	}
	b, err := r.argument(cond.slot, cond.test)
	if err != nil {
		return false, err
	}
	order := compare(a, b)
	switch cond.op {
	case "eq":
		return order == 0, nil
	case "ne":
		return order != 0, nil
	case "lt":
		return order < 0, nil
	case "gt":
		return order > 0, nil
	case "le":
		return order <= 0, nil
	case "ge":
		return order >= 0, nil
	}
	return false, fmt.Errorf("unknown comparison %q", cond.op)
}

func (c *compiler) guard(o *aetext.Node, opt *option) error {
	if v, ok := o.Field("visible"); ok {
		guard, err := c.condition(v, 1)
		if err != nil {
			return err
		}
		opt.visible = guard
	}
	if v, ok := o.Field("enabled"); ok {
		guard, err := c.condition(v, 1)
		if err != nil {
			return err
		}
		opt.enabled = guard
		opt.reason = stringField(o, "reason")
		if !validID(opt.reason) {
			return fmt.Errorf("disabled option %q needs a reason key", opt.id)
		}
	} else if _, has := o.Field("reason"); has {
		return fmt.Errorf("reason requires an enabled condition on %q", opt.id)
	}
	return nil
}

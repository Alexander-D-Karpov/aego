package dialogue

import (
	"fmt"
	"slices"
	"unsafe"

	"go.akarpov.ru/aego/format/aetext"
)

// Cursor stores local data by name. Shared facts live in the host's own save section.
func (s State) Cursor() aetext.Value {
	visited := make([]aetext.Value, len(s.Visited))
	for i, id := range s.Visited {
		visited[i] = aetext.String(id)
	}
	vars := make([]aetext.Field, 0, len(s.Values))
	for _, v := range s.Values {
		if v.Name != "" {
			vars = append(vars, v)
		}
	}
	stack := make([]aetext.Value, len(s.Stack))
	for i, f := range s.Stack {
		stack[i] = aetext.Struct(aetext.Field{Name: "call", Value: aetext.String(f.Call)}, aetext.Field{Name: "locals", Value: aetext.Struct(slices.Clone(f.Locals)...)})
	}
	fields := []aetext.Field{
		{Name: "remaining", Value: aetext.Int(s.Remaining)},
		{Name: "visited", Value: aetext.List(visited...)},
		{Name: "values", Value: aetext.Struct(vars...)},
		{Name: "stack", Value: aetext.List(stack...)}}
	if len(s.History) > 0 {
		items := make([]aetext.Value, len(s.History))
		for i, t := range s.History {
			items[i] = aetext.List(aetext.String(t.Node), aetext.String(t.Answer))
		}
		fields = append(fields, aetext.Field{Name: "history", Value: aetext.List(items...)})
	}
	if s.Result.Kind != aetext.VInvalid {
		fields = append(fields, aetext.Field{Name: "result", Value: s.Result})
	}
	return aetext.Struct(fields...)
}

func (s *State) ReadCursor(value aetext.Value) error {
	if value.Kind != aetext.VStruct || len(value.Obj) < 4 || len(value.Obj) > 6 {
		return ErrStale
	}
	n := aetext.Node{Fields: value.Obj}
	left, _ := n.Field("remaining")
	visited, _ := n.Field("visited")
	vars, _ := n.Field("values")
	stack, _ := n.Field("stack")
	if left.Kind != aetext.VInt || left.Int < 0 || visited.Kind != aetext.VList || len(visited.List) > MaxNodes || vars.Kind != aetext.VStruct || len(vars.Obj) > MaxVariables || stack.Kind != aetext.VList || len(stack.List) > MaxFrames {
		return ErrStale
	}
	st := *s
	fields := 4
	result, ok := n.Field("result")
	if ok {
		fields++
	}
	st.History = nil
	if history, ok := n.Field("history"); ok {
		fields++
		if history.Kind != aetext.VList || len(history.List) > MaxHistory {
			return ErrStale
		}
		for _, v := range history.List {
			if v.Kind != aetext.VList || len(v.List) != 2 || v.List[0].Kind != aetext.VString || v.List[1].Kind != aetext.VString {
				return ErrStale
			}
			t := Turn{Node: v.List[0].Str, Answer: v.List[1].Str}
			if !validID(t.Node) || t.Answer != "" && !validID(t.Answer) {
				return ErrStale
			}
			st.History = append(st.History, t)
		}
	}
	if fields != len(value.Obj) {
		return ErrStale
	}
	st.Result = result
	st.Remaining = left.Int
	st.Values = slices.Clone(vars.Obj)
	st.Visited = nil
	st.Stack = nil
	for _, id := range visited.List {
		if id.Kind != aetext.VString || !validID(id.Str) {
			return ErrStale
		}
		st.Visited = append(st.Visited, id.Str)
	}
	for _, f := range stack.List {
		if f.Kind != aetext.VStruct || len(f.Obj) != 2 {
			return ErrStale
		}
		frame := aetext.Node{Fields: f.Obj}
		id := stringField(&frame, "call")
		locals, _ := frame.Field("locals")
		if !validID(id) || locals.Kind != aetext.VStruct || len(locals.Obj) > MaxVariables {
			return ErrStale
		}
		st.Stack = append(st.Stack, Frame{id, slices.Clone(locals.Obj)})
	}
	*s = st
	return nil
}

func (g *Graph) cursorFields(values []aetext.Field, frame bool) ([]aetext.Field, error) {
	if len(values) > MaxVariables {
		return nil, ErrStale
	}
	indexed := g.defaults()
	var seen [MaxVariables]bool
	for _, field := range values {
		if field.Name == "" && field.Value.Kind == aetext.VInvalid && !frame {
			continue
		}
		j, err := g.slot(field.Name)
		if err != nil {
			return nil, err
		}
		if seen[j] || indexed[j].Name == "" || frame && g.variables[j].scope == "session" {
			return nil, fmt.Errorf("invalid cursor field %q", field.Name)
		}
		v, err := g.variables[j].check(field.Value)
		if err != nil {
			return nil, err
		}
		seen[j] = true
		indexed[j].Value = v
	}
	for j, v := range indexed {
		if v.Name != "" && (!frame || g.variables[j].scope != "session") && !seen[j] {
			return nil, fmt.Errorf("missing cursor value %q", v.Name)
		}
	}
	if frame {
		indexed = slices.DeleteFunc(indexed, func(f aetext.Field) bool { return f.Name == "" || g.variables[g.vars[f.Name]].scope == "session" })
	}
	return indexed, nil
}

func (g *Graph) validateState(s *State, i int) error {
	if s.Phase == End && g.nodes[i].output >= 0 {
		v, err := g.variables[g.nodes[i].output].check(s.Result)
		if err != nil {
			return err
		}
		s.Result = v
	} else if s.Result.Kind != aetext.VInvalid {
		return ErrStale
	}
	if len(s.Stack) > MaxFrames || len(s.Visited) > len(g.nodes) || s.Remaining < 0 || s.Remaining > g.nodes[i].ticks {
		return ErrStale
	}
	if s.Phase == Cancelled || s.Phase == Failed || s.Phase == End {
		if s.Remaining != 0 || s.Phase == End && len(s.Stack) > 0 {
			return ErrStale
		}
	} else if g.nodes[i].ticks != 0 && s.Remaining == 0 {
		return ErrStale
	}
	for j, name := range s.Visited {
		if _, ok := g.index[name]; !ok || j > 0 && s.Visited[j-1] >= name {
			return fmt.Errorf("invalid visited point %q", name)
		}
	}
	if _, ok := slices.BinarySearch(s.Visited, s.Node); !ok {
		return fmt.Errorf("missing visit to %q", s.Node)
	}
	if len(s.History) > MaxHistory || int64(len(s.History)) > s.Step {
		return ErrStale
	}
	for _, t := range s.History {
		if _, seen := slices.BinarySearch(s.Visited, t.Node); !seen {
			return ErrStale
		}
		if _, _, ok := g.turnKeys(t); !ok {
			return fmt.Errorf("invalid history entry at %q", t.Node)
		}
	}
	values, err := g.cursorFields(s.Values, false)
	if err != nil {
		return err
	}
	s.Values = values
	s.Stack = slices.Clone(s.Stack)
	for j := range s.Stack {
		f := &s.Stack[j]
		if at, ok := g.index[f.Call]; !ok || g.nodes[at].kind != "call" {
			return fmt.Errorf("unknown call point %q", f.Call)
		}
		f.Locals, err = g.cursorFields(f.Locals, true)
		if err != nil {
			return err
		}
	}
	return nil
}

// Fork keeps the exact visible options while the host restores its own globals.
func (r *Run) Fork() *Run {
	out := *r
	out.state = r.state.Clone()
	out.choices = slices.Clone(r.choices)
	out.seen = slices.Clone(r.seen)
	out.spareSeen, out.spareHistory, out.spareChoices = nil, nil, nil
	out.pending = aetext.Node{}
	return &out
}

func (r *Run) Size() int {
	size := int(unsafe.Sizeof(*r)) + cap(r.state.Used)*int(unsafe.Sizeof("")) + (cap(r.seen)+cap(r.spareSeen))*8 + (cap(r.choices)+cap(r.spareChoices))*int(unsafe.Sizeof(Offer{})) + len(r.state.Stack)*int(unsafe.Sizeof(Frame{}))
	cost := func(fields []aetext.Field) int {
		n := len(fields) * int(unsafe.Sizeof(aetext.Field{}))
		for _, f := range fields {
			n += len(f.Value.Str)
		}
		return n
	}
	for i := range r.state.Stack {
		size += cost(r.state.Stack[i].Locals)
	}
	return size + cost(r.state.Values) + (cap(r.state.History)+cap(r.spareHistory))*int(unsafe.Sizeof(Turn{}))
}

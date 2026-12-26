package dialogue

import (
	"fmt"
	"math"
	"slices"

	"go.akarpov.ru/aego/format/aetext"
)

const maxWork = MaxNodes * 4

func (g *Graph) defaults() []aetext.Field {
	if len(g.variables) == 0 {
		return nil
	}
	values := make([]aetext.Field, len(g.variables))
	for i := range g.variables {
		v := &g.variables[i]
		if v.scope != "global" && v.scope != "player" {
			values[i] = aetext.Field{Name: v.name, Value: v.initial}
		}
	}
	return values
}

func (g *Graph) assign(s *State, args []aetext.Field, scope string) error {
	if len(args) > len(g.variables) {
		return fmt.Errorf("too many arguments")
	}
	var assigned [MaxVariables]bool
	for _, a := range args {
		slot, err := g.slot(a.Name)
		if err != nil {
			return err
		}
		x := &g.variables[slot]
		if x.scope != scope || assigned[slot] {
			return fmt.Errorf("unexpected %s argument %q", scope, a.Name)
		}
		v, err := x.check(a.Value)
		if err != nil {
			return err
		}
		s.Values[slot].Value = v
		assigned[slot] = true
	}
	return nil
}

func (r *Run) Value(name string) (aetext.Value, error) {
	slot, err := r.graph.slot(name)
	if err != nil {
		return aetext.Value{}, err
	}
	return r.read(slot)
}

func (r *Run) offers(n *node) ([]Offer, bool, error) {
	choices := slices.Grow(r.spareChoices[:0], len(n.options))
	active := false
	for i := range n.options {
		o := &n.options[i]
		if o.once {
			if _, used := slices.BinarySearch(r.state.Used, o.id); used {
				continue
			}
		}
		visible, err := r.evaluate(&o.visible)
		if err != nil {
			return nil, false, err
		}
		if r.trace != nil && o.visible.op != "" {
			r.trace.test(fmt.Sprintf("%s.visible=%t", o.id, visible))
		}
		if !visible {
			continue
		}
		enabled, err := r.evaluate(&o.enabled)
		if err != nil {
			return nil, false, err
		}
		if r.trace != nil && o.enabled.op != "" {
			r.trace.test(fmt.Sprintf("%s.enabled=%t", o.id, enabled))
		}
		reason := ""
		if enabled {
			active = true
		} else {
			reason = o.reason
		}
		choices = append(choices, Offer{ID: o.id, Text: o.text, Enabled: enabled, Reason: reason})
	}
	return choices, active, nil
}

func (r *Run) Refresh(t Ticket) (bool, error) {
	if t != r.Ticket() || r.Phase() != Choice {
		return false, ErrStale
	}
	r.budget = maxWork
	n := &r.graph.nodes[r.at]
	choices, active, err := r.offers(n)
	if err != nil {
		return false, r.fail(err)
	}
	if !active {
		return true, r.take(n.next)
	}
	if slices.Equal(choices, r.choices) {
		r.spareChoices = choices[:0]
		return false, nil
	}
	if r.state.Step >= math.MaxInt64-1 {
		return false, r.fail(fmt.Errorf("presentation limit at %q", n.id))
	}
	r.state.Step++
	r.spareChoices, r.choices = r.choices[:0], choices
	return true, nil
}

func (r *Run) fail(err error) error {
	r.choices = nil
	r.state.Phase = Failed
	r.state.Remaining = 0
	return fmt.Errorf("dialogue %q: %w", r.state.Node, err)
}

type trace struct {
	nodes, edges, tests []string
	record              *Inspection
}

func (r *Run) cross(e edge) {
	if r.trace != nil {
		if r.trace.record == nil {
			r.trace.edges = append(r.trace.edges, e.id)
		} else if stop := r.trace.record.current(); stop != nil {
			stop.Edge = e.id
		}
	}
}
func (r *Run) take(e edge) error {
	r.cross(e)
	return r.follow(e.target)
}
func (r *Run) follow(i int) error { return r.apply(i, nil, -1, aetext.Value{}) }

// Stage all assignments up to the next wait. A failed instant chain publishes no writes.
func (r *Run) apply(i int, answer *option, slot int, value aetext.Value) error {
	work := *r
	// The current wait stays intact until the entire chain and its facts commit.
	work.seen = append(r.spareSeen[:0], r.seen...)
	work.state.History = append(r.spareHistory[:0], r.state.History...)
	work.state.Values = slices.Clone(r.state.Values)
	work.state.Stack = slices.Clone(r.state.Stack)
	work.choices = nil
	work.budget = maxWork
	work.pending = aetext.Node{}
	if slot >= 0 {
		if err := work.set(slot, value); err != nil {
			return r.fail(err)
		}
	}
	if answer != nil {
		work.state.remember(Turn{Node: work.state.Node, Answer: answer.id})
		if answer.once {
			pos, _ := slices.BinarySearch(work.state.Used, answer.id)
			work.state.Used = slices.Insert(slices.Clone(work.state.Used), pos, answer.id)
		}
	}
	if err := work.execute(i); err != nil {
		return r.fail(err)
	}
	if len(work.pending.Fields) > 0 {
		if err := work.facts.ApplyFacts(work.pending.Fields); err != nil {
			return r.fail(err)
		}
		work.pending.Fields = nil
	}
	work.spareSeen = r.seen[:0]
	work.spareHistory = r.state.History[:0]
	work.spareChoices = r.choices[:0]
	*r = work
	return nil
}

func (r *Run) call(n *node) error {
	r.budget -= len(r.graph.variables) + len(n.params)
	if r.budget < 0 {
		return fmt.Errorf("call budget exhausted at %q", n.id)
	}
	if len(r.state.Stack) >= MaxFrames {
		return fmt.Errorf("call stack exhausted at %q", n.id)
	}
	frame := Frame{Call: n.id}
	values := r.graph.defaults()
	for j := range n.params {
		p := &n.params[j]
		arg, err := r.argument(p.slot, p.input)
		if err != nil {
			return err
		}
		values[p.slot].Value = arg
	}
	for j := range r.graph.variables {
		switch r.graph.variables[j].scope {
		case "local", "parameter":
			if r.trace != nil && r.trace.record != nil {
				r.trace.record.change(r.state.Values[j], values[j].Value)
			}
			frame.Locals = append(frame.Locals, r.state.Values[j])
			r.state.Values[j] = values[j]
		}
	}
	r.state.Stack = append(r.state.Stack, frame)
	return nil
}

func (r *Run) resume(n *node) (int, error) {
	i := len(r.state.Stack) - 1
	if i < 0 {
		return 0, fmt.Errorf("return outside a call at %q", r.state.Node)
	}
	frame := r.state.Stack[i]
	call := &r.graph.nodes[r.graph.index[frame.Call]]
	var value aetext.Value
	if !r.graph.compatible(call.output, n.output) {
		return 0, fmt.Errorf("invalid return to %q", call.id)
	}
	if call.output >= 0 {
		v, err := r.read(n.output)
		if err != nil {
			return 0, err
		}
		value = v
	}
	r.state.Stack = r.state.Stack[:i]
	for _, old := range frame.Locals {
		slot := r.graph.vars[old.Name]
		if r.trace != nil && r.trace.record != nil {
			r.trace.record.change(r.state.Values[slot], old.Value)
		}
		r.state.Values[slot] = old
	}
	if call.output >= 0 {
		if err := r.set(call.output, value); err != nil {
			return 0, err
		}
	}
	e := call.next
	r.cross(e)
	return e.target, nil
}

func (r *Run) execute(i int) error {
	for step := 0; step < MaxNodes && r.budget > 0 && r.state.Step < math.MaxInt64-1; step++ {
		n := &r.graph.nodes[i]
		if r.trace != nil {
			if r.trace.record == nil {
				r.trace.nodes = append(r.trace.nodes, n.id)
			} else {
				r.trace.record.visit(n, len(r.state.Stack))
			}
		}
		r.budget--
		r.state.Step++
		r.at, r.state.Node = i, n.id
		r.seen.mark(i)
		i = n.next.target
		switch n.kind {
		case "entry", "jump":
			r.cross(n.next)
			continue
		case "set", "add":
			if err := r.write(n); err != nil {
				return fmt.Errorf("at %q: %w", n.id, err)
			}
			r.cross(n.next)
			continue
		case "branch":
			yes, err := r.evaluate(&n.guard)
			if err != nil {
				return fmt.Errorf("at %q: %w", n.id, err)
			}
			out := n.next
			if !yes {
				out = n.failed
			}
			if r.trace != nil {
				r.trace.test(fmt.Sprintf("%s=%t", n.id, yes))
			}
			r.cross(out)
			i = out.target
			continue
		case "switch":
			v, err := r.read(n.slot)
			if err != nil {
				return err
			}
			out := n.next
			if r.trace != nil && r.trace.record != nil {
				r.trace.test(r.graph.variables[n.slot].name + "=" + aetext.FormatValue(v))
			}
			r.budget -= len(n.cases)
			for j := range n.cases {
				if compare(n.cases[j].value, v) == 0 {
					out = n.cases[j].next
					break
				}
			}
			r.cross(out)
			i = out.target
			continue
		case "call":
			if err := r.call(n); err != nil {
				return err
			}
			i = n.call
			continue
		case "return":
			target, err := r.resume(n)
			if err != nil {
				return err
			}
			i = target
			continue
		case "line":
			r.state.remember(Turn{Node: n.id})
		case "choice":
			options, active, err := r.offers(n)
			if err != nil {
				return fmt.Errorf("at %q: %w", n.id, err)
			}
			if !active {
				r.cross(n.next)
				continue
			}
			r.choices = options
		case "end":
			if n.output >= 0 {
				v, err := r.read(n.output)
				if err != nil {
					return err
				}
				r.state.Result = v
			}
			if len(r.state.Stack) != 0 {
				return fmt.Errorf("entry ended at %q without returning", n.id)
			}
		}
		r.state.Phase = Phase(n.kind)
		r.state.Remaining = n.ticks
		return nil
	}
	return fmt.Errorf("step budget exhausted near %q", r.state.Node)
}

// Tick closes one simulation tick after accepted input, so an answer on the final tick wins.
func (r *Run) Tick(t Ticket) error {
	if t != r.Ticket() || r.Done() {
		return ErrStale
	}
	if r.state.Remaining == 0 {
		return nil
	}
	if r.state.Remaining > 1 {
		r.state.Remaining--
		return nil
	}
	n := &r.graph.nodes[r.at]
	if n.timeout.id != "" {
		return r.take(n.timeout)
	}
	return r.take(n.next)
}

func (r *Run) Event() string {
	if r.Phase() != Wait {
		return ""
	}
	return r.graph.nodes[r.at].operation
}

func (r *Run) Signal(t Ticket, event string) error {
	return r.Deliver(t, event, aetext.Value{})
}

func (r *Run) Deliver(t Ticket, event string, payload aetext.Value) error {
	if t != r.Ticket() || event == "" || event != r.Event() {
		return ErrStale
	}
	n := &r.graph.nodes[r.at]
	if n.sample < 0 {
		if payload.Kind != aetext.VInvalid {
			return fmt.Errorf("event %q does not take a value", event)
		}
		return r.take(n.next)
	}
	value, err := r.graph.variables[n.sample].check(payload)
	if err != nil {
		return err
	}
	r.cross(n.next)
	return r.apply(n.next.target, nil, n.sample, value)
}

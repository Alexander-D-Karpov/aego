package dialogue

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/format/aetext"
)

type arm struct {
	value aetext.Value
	next  edge
}
type assignment struct {
	slot  int
	input operand
}

func (c *compiler) deadline(n *node, b *aetext.Node) error {
	v, has := b.Field("ticks")
	_, target := b.Field("timeout")
	if has {
		if v.Kind != aetext.VInt || v.Int < 1 || v.Int > 1<<31-1 {
			return fmt.Errorf("ticks must be between 1 and 2147483647")
		}
		n.ticks = v.Int
	}
	if n.kind == "wait" && n.operation == "" {
		if !has || target {
			return fmt.Errorf("timer needs ticks and a next port only")
		}
		return nil
	}
	if has != target {
		return fmt.Errorf("ticks and timeout must be supplied together")
	}
	if has {
		return c.edge(b, "timeout", &n.timeout)
	}
	return nil
}

func (c *compiler) instruction(n *node, b *aetext.Node) error {
	var allowed []string
	switch n.kind {
	case "branch":
		allowed = []string{"if", "next", "otherwise"}
		test, _ := b.Field("if")
		cond, err := c.condition(test, 1)
		if err != nil {
			return err
		}
		n.guard = cond
		if err = c.edge(b, "otherwise", &n.failed); err != nil {
			return err
		}
	case "switch", "set", "add":
		slot, err := c.graph.slot(stringField(b, "var"))
		if err != nil {
			return err
		}
		n.slot = slot
		kind := &c.graph.variables[slot]
		if n.kind == "switch" {
			if err := checkFields(b, c.layout, "var", "default"); err != nil {
				return err
			}
			if len(b.Blocks) < 1 || len(b.Blocks) > MaxOptions {
				return fmt.Errorf("expected 1..%d cases", MaxOptions)
			}
			for _, a := range b.Blocks {
				if a.Head != "case" || a.Label != "" || len(a.Attrs) != 0 || len(a.Blocks) != 0 {
					return fmt.Errorf("expected a case")
				}
				if err := checkFields(a, false, "value", "next"); err != nil {
					return err
				}
				literal, _ := a.Field("value")
				v, err := kind.check(literal)
				if err != nil {
					return err
				}
				for _, prev := range n.cases {
					if compare(prev.value, v) == 0 {
						return fmt.Errorf("duplicate switch case")
					}
				}
				arm := arm{value: v}
				if err = c.edge(a, "next", &arm.next); err != nil {
					return err
				}
				n.cases = append(n.cases, arm)
			}
			return c.edge(b, "default", &n.next)
		}
		allowed = []string{"var", "value", "next"}
		if kind.scope == "parameter" {
			return fmt.Errorf("parameter %q is read only", kind.name)
		}
		if n.kind == "add" && kind.kind != "int" && kind.kind != "float" {
			return fmt.Errorf("add needs a numeric variable")
		}
		v, _ := b.Field("value")
		n.value, err = c.graph.operandFor(slot, v)
		if err != nil {
			return err
		}
	case "wait":
		allowed = []string{"event", "receive", "ticks", "next", "timeout"}
		if _, has := b.Field("receive"); has {
			slot, err := c.graph.slot(stringField(b, "receive"))
			if err != nil {
				return err
			}
			if c.graph.variables[slot].scope == "parameter" || stringField(b, "event") == "" {
				return fmt.Errorf("receive needs an event and writable variable")
			}
			n.sample = slot
		}
		if _, ok := b.Field("event"); ok {
			n.operation = stringField(b, "event")
			if !validID(n.operation) {
				return fmt.Errorf("invalid event ID")
			}
		}
		if err := c.deadline(n, b); err != nil {
			return err
		}
	case "call":
		allowed = []string{"entry", "args", "next", "store"}
		if _, ok := b.Field("store"); ok {
			slot, err := c.graph.slot(stringField(b, "store"))
			if err != nil {
				return err
			}
			if c.graph.variables[slot].scope == "parameter" {
				return fmt.Errorf("cannot store a result in a parameter")
			}
			n.output = slot
		}
		n.entry = stringField(b, "entry")
		j, ok := c.graph.index[n.entry]
		if !ok || c.graph.nodes[j].kind != "entry" {
			return fmt.Errorf("unknown entry ID %q", n.entry)
		}
		n.call = j
		if args, ok := b.Field("args"); ok {
			if args.Kind != aetext.VStruct || len(args.Obj) > MaxVariables {
				return fmt.Errorf("expected named arguments")
			}
			seen := map[string]bool{}
			for _, pair := range args.Obj {
				slot, err := c.graph.slot(pair.Name)
				if err != nil {
					return err
				}
				if seen[pair.Name] || c.graph.variables[slot].scope != "parameter" {
					return fmt.Errorf("invalid parameter %q", pair.Name)
				}
				seen[pair.Name] = true
				o, err := c.graph.operandFor(slot, pair.Value)
				if err != nil {
					return err
				}
				n.params = append(n.params, assignment{slot, o})
			}
		}
	case "return":
		if _, ok := b.Field("value"); ok {
			slot, err := c.graph.slot(stringField(b, "value"))
			if err != nil {
				return err
			}
			n.output = slot
		}
		return checkFields(b, c.layout, "value")
	default:
		return fmt.Errorf("unknown operation %q", n.kind)
	}
	if err := checkFields(b, c.layout, allowed...); err != nil {
		return err
	}
	return c.edge(b, "next", &n.next)
}

func (n *node) successors() []int {
	var edges []int
	for _, e := range []edge{n.next, n.failed, n.timeout} {
		if e.id != "" {
			edges = append(edges, e.target)
		}
	}
	for i := range n.options {
		edges = append(edges, n.options[i].next.target)
	}
	for i := range n.cases {
		edges = append(edges, n.cases[i].next.target)
	}
	return edges
}

// Warnings returns structural findings, independent of the current game state.
func (g *Graph) Warnings() []string { return slices.Clone(g.warnings) }

func (g *Graph) checkRoutes() error {
	if len(g.entries) == 0 {
		return fmt.Errorf("dialogue has no entry")
	}
	reverse := make([][]int, len(g.nodes))
	var queue, starts []int
	called := map[int]bool{}
	for i := range g.nodes {
		n := &g.nodes[i]
		switch n.kind {
		case "end", "return":
			queue = append(queue, i)
		case "entry":
			starts = append(starts, i)
		case "call":
			called[n.call] = true
		}
		for _, j := range n.successors() {
			reverse[j] = append(reverse[j], i)
		}
	}
	exits := walk(queue, func(i int) []int { return reverse[i] })
	for i, n := range g.nodes {
		if !exits[i] {
			return fmt.Errorf("node %q has no path to an end or return", n.id)
		}
	}
	if len(called) > 0 {
		returns := walk(indices(g.nodes, "return"), func(i int) []int { return reverse[i] })
		for i, n := range g.nodes {
			if called[i] && !returns[i] {
				return fmt.Errorf("called entry %q cannot return", n.id)
			}
		}
	}
	seen := walk(starts, func(i int) []int { return g.nodes[i].successors() })
	actions := make(map[[2]string]string)
	for i, n := range g.nodes {
		if n.kind == "action" {
			key := [2]string{n.operation, n.argument}
			if first, ok := actions[key]; ok {
				g.warnings = append(g.warnings, fmt.Sprintf("nodes %q and %q call %s(%s) again, check for duplicate effects", first, n.id, n.operation, n.argument))
			} else {
				actions[key] = n.id
			}
		}
		if !seen[i] {
			g.warnings = append(g.warnings, fmt.Sprintf("unreachable node %q", n.id))
		}
	}
	g.cycles()
	return nil
}

func indices(nodes []node, kind string) []int {
	var out []int
	for i := range nodes {
		if nodes[i].kind == kind {
			out = append(out, i)
		}
	}
	return out
}

func walk(starts []int, edges func(int) []int) map[int]bool {
	visited := map[int]bool{}
	stack := slices.Clone(starts)
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !visited[i] {
			visited[i] = true
			stack = append(stack, edges(i)...)
		}
	}
	return visited
}

// Find cyclic components of the immediate control flow with iterative Kosaraju traversal.
func (g *Graph) cycles() {
	size := len(g.nodes)
	forward, reverse := make([][]int, size), make([][]int, size)
	for i := range g.nodes {
		n := &g.nodes[i]
		switch n.kind {
		case "line", "wait", "action":
			continue
		case "choice":
			forward[i] = []int{n.next.target}
		default:
			forward[i] = n.successors()
		}
		if n.kind == "call" {
			forward[i] = append(forward[i], n.call)
		}
		for _, j := range forward[i] {
			reverse[j] = append(reverse[j], i)
		}
	}
	seen := make([]bool, size)
	var order, stack []int
	for i := range g.nodes {
		stack = append(stack, i)
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if j < 0 {
				order = append(order, ^j)
				continue
			}
			if seen[j] {
				continue
			}
			seen[j] = true
			stack = append(stack, ^j)
			stack = append(stack, forward[j]...)
		}
	}
	clear(seen)
	for i := len(order) - 1; i >= 0; i-- {
		root := order[i]
		if seen[root] {
			continue
		}
		stack = append(stack, root)
		count := 0
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[j] {
				continue
			}
			seen[j] = true
			count++
			stack = append(stack, reverse[j]...)
		}
		if count > 1 || slices.Contains(forward[root], root) {
			g.warnings = append(g.warnings, fmt.Sprintf("possible immediate loop at %q", g.nodes[root].id))
		}
	}
}

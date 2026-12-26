package dialogue

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/format/aetext"
)

func (g *Graph) compatible(a, b int) bool {
	if a < 0 || b < 0 {
		return a == b
	}
	x, y := &g.variables[a], &g.variables[b]
	return x.kind == y.kind && x.optional == y.optional && slices.Equal(x.choices, y.choices)
}

// Propagate entry signatures only along local edges. Calls start a new scope.
func (g *Graph) checkCalls() error {
	const unseen = -2
	returns := make([]int, len(g.nodes))
	for i := range returns {
		returns[i] = unseen
	}
	queue := indices(g.nodes, "entry")
	for _, i := range queue {
		returns[i] = g.nodes[i].output
	}
	for i := range g.nodes {
		n := &g.nodes[i]
		if n.kind == "call" && !g.compatible(n.output, g.nodes[n.call].output) {
			return fmt.Errorf("incompatible result at call %q to %q", n.id, n.entry)
		}
	}
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		n := &g.nodes[i]
		if (n.kind == "return" || n.kind == "end") && !g.compatible(returns[i], n.output) {
			return fmt.Errorf("wrong return type at %q", n.id)
		}
		for _, j := range n.successors() {
			if returns[j] == unseen {
				returns[j] = returns[i]
				queue = append(queue, j)
			} else if !g.compatible(returns[j], returns[i]) {
				return fmt.Errorf("incompatible return signatures meet at %q", g.nodes[j].id)
			}
		}
	}
	return nil
}

func (r *Run) ResultValue() (aetext.Value, bool) {
	if r.Phase() == End && r.graph.nodes[r.at].output >= 0 {
		return r.state.Result, true
	}
	return aetext.Value{}, false
}

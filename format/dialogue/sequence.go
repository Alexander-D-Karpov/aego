package dialogue

import (
	"fmt"

	"go.akarpov.ru/aego/core/ids"
)

// Sequence returns the prepared timeline requested by the current action.
func (r *Run) Sequence() ids.AssetID {
	if r.Phase() != Command {
		return ids.AssetID{}
	}
	return r.graph.nodes[r.at].sequence
}

// EntryName resolves a persistent entry ID after an author renames its public command.
func (g *Graph) EntryName(id string) (string, bool) {
	i, ok := g.index[id]
	if !ok || g.nodes[i].kind != "entry" {
		return "", false
	}
	return g.nodes[i].entry, true
}

// SequenceCalls follows calls and continuations reachable from an entry ID, or all public entries when empty.
func (g *Graph) SequenceCalls(entry string, visit func(string, ids.AssetID) error) error {
	var starts []int
	if entry != "" {
		if _, ok := g.EntryName(entry); !ok {
			return fmt.Errorf("unknown dialogue entry ID %q", entry)
		}
		starts = []int{g.index[entry]}
	}
	linked := false
	for i := range g.nodes {
		if !g.nodes[i].sequence.IsZero() {
			linked = true
			break
		}
	}
	if !linked {
		return nil
	}
	if entry == "" {
		starts = indices(g.nodes, "entry")
	}
	reachable := walk(starts, func(i int) []int {
		n := &g.nodes[i]
		out := n.successors()
		if n.kind == "call" {
			out = append(out, n.call)
		}
		return out
	})
	for i := range g.nodes {
		n := &g.nodes[i]
		if !n.sequence.IsZero() && reachable[i] {
			if err := visit(n.id, n.sequence); err != nil {
				return err
			}
		}
	}
	return nil
}

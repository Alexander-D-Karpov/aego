package tiles

import (
	"math"
	"slices"

	"go.akarpov.ru/aego/core/mathx"
)

// Bound the broad phase even when many agents occupy the same cell.
const agentsPerBucket = 32

type agentBucket struct{ x, y float64 }

type agentNeighborhood struct {
	width      float64
	heads      map[agentBucket]int
	next       []int
	candidates []int
	nearby     []NeighborAgent
}

func (n *agentNeighborhood) cell(pos mathx.Vec2) agentBucket {
	return agentBucket{math.Floor(float64(pos.X) / n.width), math.Floor(float64(pos.Y) / n.width)}
}

func (n *agentNeighborhood) build(agents []NeighborAgent) {
	if len(agents) <= agentsPerBucket {
		return
	}
	if n.heads == nil {
		n.heads = make(map[agentBucket]int)
	}
	clear(n.heads)
	n.width = .25
	for _, a := range agents {
		if r := float64(a.Radius); r > 0 && !math.IsInf(r, 0) {
			n.width = max(n.width, 2*r+.25)
		}
	}
	n.next = slices.Grow(n.next[:0], len(agents))[:len(agents)]
	// One-based links let an absent cell terminate traversal. Reverse insertion preserves scene order within each bucket.
	for i := len(agents) - 1; i >= 0; i-- {
		key := n.cell(agents[i].Position)
		n.next[i], n.heads[key] = n.heads[key], i+1
	}
}

func (n *agentNeighborhood) around(pos mathx.Vec2, agents []NeighborAgent) []NeighborAgent {
	if len(agents) <= agentsPerBucket {
		return agents
	}
	center := n.cell(pos)
	n.candidates = n.candidates[:0]
	for dy := -1; dy <= 1; dy++ {
		y := center.y + float64(dy)
		if dy != 0 && y == center.y {
			continue
		}
		for dx := -1; dx <= 1; dx++ {
			x := center.x + float64(dx)
			if dx != 0 && x == center.x {
				continue
			}
			link := n.heads[agentBucket{x, y}]
			for seen := 0; link != 0 && seen < agentsPerBucket; seen++ {
				n.candidates = append(n.candidates, link-1)
				link = n.next[link-1]
			}
		}
	}
	slices.Sort(n.candidates)
	n.nearby = n.nearby[:0]
	for _, i := range n.candidates {
		n.nearby = append(n.nearby, agents[i])
	}
	return n.nearby
}

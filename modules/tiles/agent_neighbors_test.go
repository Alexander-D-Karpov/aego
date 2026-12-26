package tiles

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
)

func TestAgentNeighborhoodBoundsAndStableOrder(t *testing.T) {
	agents := make([]NeighborAgent, 4096)
	for i := range agents {
		agents[i] = NeighborAgent{Position: mathx.V2(float32(i+3), 7), Radius: .375}
	}
	agents[11].Position = mathx.V2(-1.125, 0)
	agents[127].Position = mathx.V2(.125, 0)
	agents[200].Position = mathx.V2(-.75, 0)
	var n agentNeighborhood
	n.build(agents)
	pos := agents[200].Position
	got := n.around(pos, agents)
	if len(got) != 3 || got[0] != agents[11] || got[1] != agents[127] || got[2] != agents[200] {
		t.Fatalf("neighbors at negative cell boundary: %v", got)
	}
	for i := range agents {
		agents[i].Position = pos
	}
	n.build(agents)
	if len(n.around(pos, agents)) != agentsPerBucket {
		t.Fatal("unbounded crowded-cell scan")
	}
	agents[22].Position = mathx.V2(80, 80)
	n.build(agents)
	if got := n.around(agents[22].Position, agents); len(got) != 1 || got[0] != agents[22] {
		t.Fatal("stale neighbor locations after movement")
	}
}

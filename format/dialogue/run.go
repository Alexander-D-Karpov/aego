package dialogue

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

type Phase string

const (
	Line      Phase = "line"
	Choice    Phase = "choice"
	Command   Phase = "action"
	End       Phase = "end"
	Cancelled Phase = "cancelled"
	Failed    Phase = "failed"
)

var ErrStale = errors.New("dialogue: stale response or wrong player")
var ErrOption = errors.New("dialogue: option is not available")

// Ticket identifies one wait. Restoring a run invalidates tickets from the old world.
type Ticket struct {
	Run, Generation, Step int64
	Player                int
}

type Offer struct {
	ID, Text string
}

// State carries stable logical identities only. Asset and owner are resolved by the world.
type State struct {
	Run, Step   int64
	Player      int
	Entry, Node string
	Phase       Phase
	Used        []string
}

func (s State) Clone() State { s.Used = slices.Clone(s.Used); return s }

type Run struct {
	graph      *Graph
	generation int64
	state      State
	at         int
	choices    []option
}

func (g *Graph) Start(entry string, run, generation int64, player int) (*Run, error) {
	i, ok := g.entries[entry]
	if !ok {
		return nil, fmt.Errorf("dialogue: unknown entry %q", entry)
	}
	if run <= 0 || generation <= 0 || player < 0 || player > 3 {
		return nil, ErrStale
	}
	r := &Run{graph: g, generation: generation, state: State{Entry: g.nodes[i].id, Run: run, Player: player}}
	if err := r.follow(i); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Run) Snapshot() State { return r.state.Clone() }
func (r *Run) Ticket() Ticket  { return Ticket{r.state.Run, r.generation, r.state.Step, r.state.Player} }
func (r *Run) Phase() Phase    { return r.state.Phase }
func (r *Run) Node() string    { return r.state.Node }
func (r *Run) Done() bool {
	return r.state.Phase == End || r.state.Phase == Cancelled || r.state.Phase == Failed
}
func (r *Run) Text() string {
	if r.state.Phase == Line {
		return r.graph.nodes[r.at].text
	}
	return ""
}
func (r *Run) Result() string {
	if r.state.Phase == End {
		return r.graph.nodes[r.at].result
	}
	return ""
}
func (r *Run) Command() (name, argument string) {
	if r.state.Phase != Command {
		return "", ""
	}
	n := &r.graph.nodes[r.at]
	return n.operation, n.argument
}
func (r *Run) Count() int { return len(r.choices) }
func (r *Run) Offer(i int) (Offer, bool) {
	if uint(i) >= uint(len(r.choices)) {
		return Offer{}, false
	}
	o := r.choices[i]
	return Offer{o.id, o.text}, true
}

func (r *Run) offer(n *node) {
	r.choices = r.choices[:0]
	for _, o := range n.options {
		if o.once {
			if _, used := slices.BinarySearch(r.state.Used, o.id); used {
				continue
			}
		}
		r.choices = append(r.choices, o)
	}
}

func (r *Run) follow(i int) error {
	r.choices = r.choices[:0]
	for step := 0; step < MaxNodes && r.state.Step < math.MaxInt64; step++ {
		n := &r.graph.nodes[i]
		r.state.Step++
		r.at, r.state.Node = i, n.id
		switch n.kind {
		case "entry", "jump":
			i = n.next.target
			continue
		case "choice":
			r.offer(n)
			if len(r.choices) == 0 {
				i = n.next.target
				continue
			}
		}
		r.state.Phase = Phase(n.kind)
		return nil
	}
	r.state.Phase = Failed
	return fmt.Errorf("dialogue: step budget exhausted near %q", r.state.Node)
}

func (r *Run) Advance(t Ticket) error {
	if t != r.Ticket() || r.Phase() != Line {
		return ErrStale
	}
	return r.follow(r.graph.nodes[r.at].next.target)
}

func (r *Run) Choose(t Ticket, id string) error {
	if t != r.Ticket() || r.Phase() != Choice {
		return ErrStale
	}
	for _, o := range r.choices {
		if o.id != id {
			continue
		}
		if o.once {
			i, _ := slices.BinarySearch(r.state.Used, id)
			r.state.Used = slices.Insert(r.state.Used, i, id)
		}
		return r.follow(o.next.target)
	}
	return ErrOption
}

func (r *Run) Resolve(t Ticket, ok bool) error {
	if t != r.Ticket() || r.Phase() != Command {
		return ErrStale
	}
	n := &r.graph.nodes[r.at]
	if !ok {
		return r.follow(n.failed.target)
	}
	return r.follow(n.next.target)
}

func (r *Run) Cancel(t Ticket) error {
	if t != r.Ticket() || r.Done() {
		return ErrStale
	}
	r.choices = nil
	r.state.Phase = Cancelled
	return nil
}

func (g *Graph) Restore(s State, generation int64) (*Run, error) {
	i, ok := g.index[s.Node]
	if !ok || s.Run <= 0 || s.Step <= 0 || s.Step == math.MaxInt64 || generation <= 0 || s.Player < 0 || s.Player > 3 || len(s.Used) > MaxEdges {
		return nil, ErrStale
	}
	if entry, found := g.index[s.Entry]; !found || g.nodes[entry].kind != "entry" {
		return nil, fmt.Errorf("dialogue: unknown entry ID %q", s.Entry)
	}
	switch s.Phase {
	case Choice, Line, Command, End:
		if string(s.Phase) != g.nodes[i].kind {
			return nil, ErrStale
		}
	case Cancelled, Failed:
	default:
		return nil, ErrStale
	}
	if len(s.Used) > 0 {
		valid := map[string]bool{}
		for _, n := range g.nodes {
			for _, o := range n.options {
				if o.once {
					valid[o.id] = true
				}
			}
		}
		for k, id := range s.Used {
			if !valid[id] || k > 0 && id <= s.Used[k-1] {
				return nil, fmt.Errorf("dialogue: invalid one-time option %q", id)
			}
		}
	}
	r := &Run{graph: g, generation: generation, state: s.Clone(), at: i}
	if s.Phase == Choice {
		r.offer(&g.nodes[i])
		if len(r.choices) == 0 {
			return nil, ErrOption
		}
	}
	return r, nil
}

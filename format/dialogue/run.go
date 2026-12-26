package dialogue

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"slices"

	"go.akarpov.ru/aego/format/aetext"
)

type Phase string

const (
	Wait      Phase = "wait"
	Line      Phase = "line"
	Choice    Phase = "choice"
	Command   Phase = "action"
	End       Phase = "end"
	Cancelled Phase = "cancelled"
	Failed    Phase = "failed"
)

var ErrChanged = errors.New("dialogue: the offered choices changed")
var ErrStale = errors.New("dialogue: stale response or wrong player")
var ErrOption = errors.New("dialogue: option is not available")

// Ticket identifies one wait. Restoring a run invalidates tickets from the old world.
type Ticket struct {
	Run, Generation, Step int64
	Player                int
}

type Offer struct {
	ID, Text string
	Reason   string
	Enabled  bool
}

// State carries stable logical identities only. Asset and owner are resolved by the world.
type State struct {
	History     []Turn
	Result      aetext.Value
	Visited     []string
	Values      []aetext.Field
	Stack       []Frame
	Remaining   int64
	Run, Step   int64
	Player      int
	Entry, Node string
	Phase       Phase
	Used        []string
}

type Frame struct {
	Call   string
	Locals []aetext.Field
}

func (s State) Clone() State {
	s.History = slices.Clone(s.History)
	s.Used = slices.Clone(s.Used)
	s.Visited = slices.Clone(s.Visited)
	s.Values = slices.Clone(s.Values)
	s.Stack = slices.Clone(s.Stack)
	for i := range s.Stack {
		s.Stack[i].Locals = slices.Clone(s.Stack[i].Locals)
	}
	return s
}

// Only snapshots carry the sorted names. Runtime conditions read a bit by node index.
type visits []uint64

func (seen visits) mark(i int)          { seen[i/64] |= 1 << uint(i%64) }
func (seen visits) contains(i int) bool { return seen[i/64]&(1<<uint(i%64)) != 0 }

func (g *Graph) visits() visits { return make(visits, (len(g.nodes)+63)/64) }

func (r *Run) visitedNames() []string {
	var names []string
	for i, word := range r.seen {
		for word != 0 {
			names = append(names, r.graph.nodes[64*i+bits.TrailingZeros64(word)].id)
			word &= word - 1
		}
	}
	slices.Sort(names)
	return names
}

type Run struct {
	graph           *Graph
	generation      int64
	state           State
	at              int
	choices         []Offer
	seen, spareSeen visits
	spareChoices    []Offer
	spareHistory    []Turn
	facts           Facts
	pending         aetext.Node
	budget          int
	trace           *trace
}

func (g *Graph) Start(entry string, run, generation int64, player int) (*Run, error) {
	return g.StartWith(entry, run, generation, player, nil, nil)
}

func (g *Graph) StartWith(entry string, run, generation int64, player int, facts Facts, params []aetext.Field) (*Run, error) {
	return g.start(entry, "", run, generation, player, facts, params, nil)
}
func (g *Graph) start(entry, from string, run, generation int64, player int, facts Facts, params []aetext.Field, tr *trace) (*Run, error) {
	i, ok := g.entries[entry]
	if !ok {
		return nil, fmt.Errorf("dialogue: unknown entry %q", entry)
	}
	if run <= 0 || generation <= 0 || player < 0 || player > 3 {
		return nil, ErrStale
	}
	r := &Run{graph: g, generation: generation, seen: g.visits(), state: State{Entry: g.nodes[i].id, Run: run, Player: player}}
	r.facts = facts
	r.trace = tr
	r.state.Values = g.defaults()
	if err := g.assign(&r.state, params, "parameter"); err != nil {
		return nil, err
	}
	if from != "" {
		if i, ok = g.index[from]; !ok {
			return nil, fmt.Errorf("dialogue: unknown start node %q", from)
		}
	}
	if err := r.follow(i); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Run) Depth() int { return len(r.state.Stack) }
func (r *Run) Snapshot() State {
	s := r.state.Clone()
	s.Visited = r.visitedNames()
	return s
}
func (r *Run) Ticket() Ticket { return Ticket{r.state.Run, r.generation, r.state.Step, r.state.Player} }
func (r *Run) Phase() Phase   { return r.state.Phase }
func (r *Run) Node() string   { return r.state.Node }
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
	return r.choices[i], true
}

func (r *Run) Advance(t Ticket) error {
	if t != r.Ticket() || r.Phase() != Line {
		return ErrStale
	}
	return r.take(r.graph.nodes[r.at].next)
}

func (r *Run) Choose(t Ticket, id string) error {
	if t != r.Ticket() || r.Phase() != Choice {
		return ErrStale
	}
	changed, err := r.Refresh(t)
	if err != nil {
		return err
	}
	if changed {
		return ErrChanged
	}
	for _, o := range r.choices {
		if o.ID != id || !o.Enabled {
			continue
		}
		for _, opt := range r.graph.nodes[r.at].options {
			if opt.id == id {
				r.cross(opt.next)
				return r.apply(opt.next.target, &opt, -1, aetext.Value{})
			}
		}
	}
	return ErrOption
}

func (r *Run) Resolve(t Ticket, ok bool) error {
	if t != r.Ticket() || r.Phase() != Command {
		return ErrStale
	}
	n := &r.graph.nodes[r.at]
	if !ok {
		return r.take(n.failed)
	}
	return r.take(n.next)
}

func (r *Run) Cancel(t Ticket) error {
	if t != r.Ticket() || r.Done() {
		return ErrStale
	}
	r.choices = nil
	r.state.Phase = Cancelled
	r.state.Remaining = 0
	return nil
}

func (g *Graph) Restore(s State, generation int64) (*Run, error) {
	return g.RestoreWith(s, generation, nil)
}

func (g *Graph) RestoreWith(s State, generation int64, facts Facts) (*Run, error) {
	i, ok := g.index[s.Node]
	if !ok || s.Run <= 0 || s.Step <= 0 || s.Step == math.MaxInt64 || generation <= 0 || s.Player < 0 || s.Player > 3 || len(s.Used) > MaxEdges {
		return nil, ErrStale
	}
	if entry, found := g.index[s.Entry]; !found || g.nodes[entry].kind != "entry" {
		return nil, fmt.Errorf("dialogue: unknown entry ID %q", s.Entry)
	}
	switch s.Phase {
	case Choice, Line, Command, Wait, End:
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
	if err := g.validateState(&s, i); err != nil {
		return nil, err
	}
	seen := g.visits()
	for _, id := range s.Visited {
		seen.mark(g.index[id])
	}
	s.Visited = nil
	r := &Run{graph: g, generation: generation, seen: seen, state: s.Clone(), at: i, facts: facts, budget: maxWork}
	if s.Phase == Choice {
		choices, active, err := r.offers(&g.nodes[i])
		if err != nil {
			return nil, err
		}
		if !active {
			return nil, ErrOption
		}
		r.choices = choices
	}
	return r, nil
}

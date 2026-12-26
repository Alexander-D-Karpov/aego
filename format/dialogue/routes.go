package dialogue

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"

	"go.akarpov.ru/aego/format/aetext"
)

// RouteStep addresses a wait and its outgoing edge by stable ID. A timeout advances to the last tick.
type RouteStep struct {
	Node, Edge, Option string
	Event, Payload     string
}

type Trial struct {
	Entry, From         string
	Player              int
	Parameters, Globals []aetext.Field
}

type Route struct {
	Trial         int
	Steps         []RouteStep
	Result, Issue string
}

type Report struct {
	Nodes, Edges, Conditions, Missing []string
	Finals                            []Route
	DeadEnd                           *Route
	Expanded, Budget                  int
	Truncated                         bool
}

type sandbox struct{ aetext.Node }

func (s *sandbox) Global(k string) (aetext.Value, bool) { return s.Field(k) }
func (s *sandbox) ApplyFacts(delta []aetext.Field) error {
	for _, f := range delta {
		s.SetField(f.Name, f.Value)
	}
	return nil
}

func (g *Graph) trial(t Trial, tr *trace) (*Run, error) {
	if len(t.Globals) > MaxVariables {
		return nil, fmt.Errorf("too many trial facts")
	}
	store := &sandbox{}
	for _, f := range t.Globals {
		if _, dup := store.Field(f.Name); dup {
			return nil, fmt.Errorf("duplicate trial fact %q", f.Name)
		}
		found := false
		for i := range g.variables {
			v := &g.variables[i]
			if (v.scope == "global" || v.scope == "player") && v.key(t.Player) == f.Name {
				value, err := v.check(f.Value)
				if err != nil {
					return nil, err
				}
				store.SetField(f.Name, value)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown trial fact %q", f.Name)
		}
	}
	return g.start(t.Entry, t.From, 1, 1, t.Player, store, t.Parameters, tr)
}

func (r *Run) Routes() []RouteStep {
	n := &r.graph.nodes[r.at]
	var steps []RouteStep
	push := func(e edge, id string) { steps = append(steps, RouteStep{Node: n.id, Edge: e.id, Option: id}) }
	switch r.Phase() {
	case Line:
		push(n.next, "")
	case Wait:
		if n.sample < 0 {
			push(n.next, "")
			steps[0].Event = n.operation
			break
		}
		v := &r.graph.variables[n.sample]
		offer := func(val aetext.Value) {
			steps = append(steps, RouteStep{Node: n.id, Edge: n.next.id, Event: n.operation, Payload: aetext.FormatValue(val)})
		}
		switch v.kind {
		case "enum":
			for _, s := range v.choices {
				offer(aetext.String(s))
			}
		case "bool":
			offer(aetext.Bool(false))
			offer(aetext.Bool(true))
		default:
			offer(v.initial)
		}
	case Command:
		push(n.next, "")
		push(n.failed, "")
	case Choice:
		for _, o := range r.choices {
			if !o.Enabled {
				continue
			}
			for _, opt := range n.options {
				if opt.id == o.ID {
					push(opt.next, o.ID)
					break
				}
			}
		}
	}
	if r.state.Remaining > 0 && n.timeout.id != "" {
		push(n.timeout, "")
	}
	return steps
}

func (r *Run) replay(step RouteStep) error {
	n := &r.graph.nodes[r.at]
	if r.Phase() == Wait && n.sample >= 0 && step.Node == n.id && step.Edge == n.next.id && step.Event == n.operation && step.Option == "" {
		if len(step.Payload) > MaxString*6+2 {
			return fmt.Errorf("at %q: oversized payload", n.id)
		}
		value, err := aetext.ParseValue([]byte(step.Payload), n.id)
		if err != nil {
			return fmt.Errorf("at %q: %w", n.id, err)
		}
		return r.Deliver(r.Ticket(), step.Event, value)
	}
	if r.Done() || step.Node != r.Node() || !slices.Contains(r.Routes(), step) {
		return fmt.Errorf("at node %q, missing transition %q from %q for answer %q", r.Node(), step.Edge, step.Node, step.Option)
	}
	t := r.Ticket()
	if step.Edge == n.timeout.id || r.Phase() == Wait && n.operation == "" {
		r.state.Remaining = 1
		return r.Tick(t)
	}
	switch r.Phase() {
	case Line:
		return r.Advance(t)
	case Choice:
		return r.Choose(t, step.Option)
	case Command:
		return r.Resolve(t, step.Edge == n.next.id)
	case Wait:
		return r.Signal(t, r.Event())
	}
	return ErrStale
}

// Replay never calls a game command or touches the author's save profile.
func (g *Graph) Replay(t Trial, steps []RouteStep) (*Run, int, error) {
	return g.replay(t, steps, nil)
}

func (g *Graph) replay(t Trial, steps []RouteStep, tr *trace) (*Run, int, error) {
	if len(steps) > 4096 {
		return nil, 0, fmt.Errorf("route exceeds 4096 steps")
	}
	r, err := g.trial(t, tr)
	if err != nil {
		return nil, 0, err
	}
	r.trace = tr
	defer func() { r.trace = nil }()
	work := 0
	for i, step := range steps {
		if tr != nil {
			tr.record.decision = i + 1
		}
		before := r.state.Step
		if err = r.replay(step); err != nil {
			return r, i, err
		}
		work += int(r.state.Step - before)
		if work > MaxNodes*8 {
			return r, i + 1, fmt.Errorf("route exceeded logical step budget")
		}
	}
	return r, len(steps), nil
}

func (r *Run) fingerprint() [32]byte {
	store := r.facts.(*sandbox)
	globals := slices.Clone(store.Fields)
	slices.SortFunc(globals, func(a, b aetext.Field) int { return cmp.Compare(a.Name, b.Name) })
	n := &aetext.Node{Head: "search", Label: r.Node()}
	n.SetField("player", aetext.Int(int64(r.state.Player)))
	n.SetField("entry", aetext.String(r.state.Entry))
	// Revisiting an answer changes the transcript, but only game state can affect a future branch.
	state := r.state
	state.Visited = r.visitedNames()
	state.History = nil
	n.SetField("memory", state.Cursor())
	n.SetField("facts", aetext.Struct(globals...))
	used := make([]aetext.Value, len(r.state.Used))
	for i, id := range r.state.Used {
		used[i] = aetext.String(id)
	}
	n.SetField("consumed", aetext.List(used...))
	return sha256.Sum256(aetext.EncodeAESC(n))
}

type attempt struct {
	route Route
	run   *Run
}

// Explore searches breadth first, with a seeded tie break and explicit state and memory limits.
func (g *Graph) Explore(trials []Trial, seed uint64, budget int) (Report, error) {
	out := Report{Budget: budget}
	if budget < 1 || budget > 8192 || len(trials) < 1 || len(trials) > 64 {
		return out, fmt.Errorf("expected 1..64 trials and 1..8192 states")
	}
	nodes, edges, conditions := map[string]bool{}, map[string]bool{}, map[string]bool{}
	seen := map[[32]byte]bool{}
	finals := map[string]bool{}
	collect := func(tr *trace) {
		for _, id := range tr.nodes {
			nodes[id] = true
		}
		for _, id := range tr.edges {
			edges[id] = true
		}
		for _, id := range tr.tests {
			conditions[id] = true
		}
	}
	var queue []attempt
	memory, work := 0, 0
	enqueue := func(a attempt, tr *trace, err error) {
		collect(tr)
		work += len(tr.nodes) + len(tr.tests)
		if err != nil {
			if out.DeadEnd == nil {
				a.route.Issue = err.Error()
				out.DeadEnd = &a.route
			}
			return
		}
		if a.run.Done() {
			if result := a.run.Result(); !finals[result] {
				finals[result] = true
				a.route.Result = result
				out.Finals = append(out.Finals, a.route)
			}
			return
		}
		a.run.trace = nil
		key := a.run.fingerprint()
		if seen[key] {
			return
		}
		if len(queue) >= budget || len(a.route.Steps) > 4096 {
			out.Truncated = true
			return
		}
		memory += a.run.Size() + len(a.route.Steps)*80 + len(a.run.facts.(*sandbox).Fields)*160
		if memory > 32<<20 {
			out.Truncated = true
			return
		}
		seen[key] = true
		queue = append(queue, a)
	}
	for i, t := range trials {
		tr := &trace{}
		r, err := g.trial(t, tr)
		enqueue(attempt{Route{Trial: i}, r}, tr, err)
	}
	random := rand.New(rand.NewPCG(seed, 0x747269616c))
	for i := 0; i < len(queue); i++ {
		current := queue[i]
		queue[i] = attempt{}
		out.Expanded++
		steps := current.run.Routes()
		random.Shuffle(len(steps), func(i, j int) { steps[i], steps[j] = steps[j], steps[i] })
		for _, step := range steps {
			if work >= 262144 || memory > 32<<20 {
				out.Truncated = true
				break
			}
			r := current.run.Fork()
			r.facts = &sandbox{aetext.Node{Fields: slices.Clone(current.run.facts.(*sandbox).Fields)}}
			tr := &trace{}
			r.trace = tr
			route := Route{Trial: current.route.Trial, Steps: append(slices.Clip(current.route.Steps), step)}
			err := r.replay(step)
			enqueue(attempt{route, r}, tr, err)
		}
		if work >= 262144 || memory > 32<<20 {
			out.Truncated = true
			break
		}
	}
	out.Nodes = slices.Sorted(maps.Keys(nodes))
	out.Edges = slices.Sorted(maps.Keys(edges))
	out.Conditions = slices.Sorted(maps.Keys(conditions))
	missing := func(e edge) {
		if e.id != "" && !edges[e.id] {
			out.Missing = append(out.Missing, e.id)
		}
	}
	for i := range g.nodes {
		n := &g.nodes[i]
		missing(n.next)
		missing(n.failed)
		missing(n.timeout)
		for _, o := range n.options {
			missing(o.next)
		}
		for _, a := range n.cases {
			missing(a.next)
		}
	}
	slices.Sort(out.Missing)
	return out, nil
}

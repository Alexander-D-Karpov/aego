package dialogue

import "go.akarpov.ru/aego/format/aetext"

type Change struct {
	Name          string
	Before, After aetext.Value
}

type Visit struct {
	Node, Kind, Edge string
	Decision, Depth  int
	Conditions       []string
	Changes          []Change
}

// Inspection records attempted changes, including those rolled back if a step fails.
type Inspection struct {
	Visits            []Visit
	Truncated         bool
	decision, details int
}

func (g *Graph) Inspect(t Trial, steps []RouteStep) (*Run, int, *Inspection, error) {
	out := new(Inspection)
	r, n, err := g.replay(t, steps, &trace{record: out})
	return r, n, out, err
}

func (p *Inspection) visit(n *node, depth int) {
	if len(p.Visits) >= MaxNodes {
		p.Truncated = true
		return
	}
	p.Visits = append(p.Visits, Visit{Node: n.id, Kind: n.kind, Depth: depth, Decision: p.decision})
}

func (p *Inspection) current() *Visit {
	if p.Truncated || len(p.Visits) == 0 {
		return nil
	}
	return &p.Visits[len(p.Visits)-1]
}

func (p *Inspection) detail() *Visit {
	if p.details >= MaxNodes*2 {
		p.Truncated = true
		return nil
	}
	p.details++
	return p.current()
}

func (p *Inspection) change(before aetext.Field, value aetext.Value) {
	if before.Value.Kind == value.Kind && compare(before.Value, value) == 0 {
		return
	}
	if s := p.detail(); s != nil {
		s.Changes = append(s.Changes, Change{Name: before.Name, Before: before.Value, After: value})
	}
}

func (tr *trace) test(key string) {
	if tr.record == nil {
		tr.tests = append(tr.tests, key)
	} else if s := tr.record.detail(); s != nil {
		s.Conditions = append(s.Conditions, key)
	}
}

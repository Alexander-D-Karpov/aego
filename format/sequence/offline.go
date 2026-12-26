package sequence

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
)

// Route selects answers by marker ID and declares which requests an offline world can satisfy.
type Route struct {
	Answers map[string]string
	Ready   map[string]bool
}

// TakeInputs enumerates only the inputs needed to rehearse the linked score, including nested clips.
type TakeInputs struct {
	Choices  []Decision
	Requests []string
	Globals  []string
	Flags    []string
}

func (p *Program) TakeInputs() TakeInputs {
	var fields TakeInputs
	seen := make(map[string]bool)
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			fields.Globals = append(fields.Globals, name)
		}
	}
	for _, e := range p.events() {
		add(e.When)
		switch e.Kind {
		case "choice":
			fields.Choices = append(fields.Choices, Decision{e.ID, e.Target, e.At, slices.Clone(e.Choices)})
		case "request":
			fields.Requests = append(fields.Requests, e.ID)
		case "add":
			add(e.Target)
		case "set":
			if e.Value.Kind == aetext.VBool && !slices.Contains(fields.Flags, e.Target) {
				fields.Flags = append(fields.Flags, e.Target)
			}
		}
	}
	return fields
}

type Decision struct {
	ID, Target string
	At         media.Tick
	Options    []string
}

func (d *Decision) Error() string {
	return fmt.Sprintf("sequence: choose an answer for %s at %d from %v", d.ID, d.At, d.Options)
}

type scratchFacts map[string]aetext.Value

func (f scratchFacts) Global(name string) (aetext.Value, bool) { v, ok := f[name]; return v, ok }
func (f scratchFacts) ApplyFacts(changes []aetext.Field) error {
	for _, v := range changes {
		f[v.Name] = v.Value
	}
	return nil
}

// Rehearsal has no reference to a persistence service. A backwards seek replays from the supplied checkpoint.
type Rehearsal struct {
	program         *Program
	route           Route
	initial, values scratchFacts
	start           State
	run             *Run
}

func (p *Program) Rehearse(facts map[string]aetext.Value, route Route) (*Rehearsal, error) {
	if p == nil || p.score.Iterations != 1 || len(facts) > MaxEvents || len(route.Answers) > MaxEvents || len(route.Ready) > MaxEvents {
		return nil, ErrState
	}
	db := make(scratchFacts, len(facts))
	for k, v := range facts {
		if !validFact(k) || !scalar(v) {
			return nil, fmt.Errorf("sequence: invalid initial value for %q", k)
		}
		db[k] = v
	}
	r, err := p.New(Identity{"offline", "preview", "take", "start"}, 1, db)
	if err != nil {
		return nil, err
	}
	return &Rehearsal{program: p, route: Route{maps.Clone(route.Answers), maps.Clone(route.Ready)}, initial: maps.Clone(db), values: db, start: r.Snapshot(), run: r}, nil
}

func (p *Rehearsal) Global(key string) (aetext.Value, bool) { return p.values.Global(key) }
func (p *Rehearsal) State() State                           { return p.run.Snapshot() }

func (p *Rehearsal) Seek(ctx context.Context, at media.Tick) ([]Signal, error) {
	return p.runTo(ctx, at, false)
}

// Skip keeps the same request and choice policy as Seek, including nested pauses.
func (p *Rehearsal) Skip(ctx context.Context) error {
	_, err := p.runTo(ctx, p.program.Duration(), true)
	return err
}

func (p *Rehearsal) Facts() map[string]aetext.Value { return maps.Clone(p.values) }

func (p *Rehearsal) runTo(ctx context.Context, at media.Tick, skip bool) ([]Signal, error) {
	if at < p.start.Cursor || at > p.program.Duration() {
		return nil, ErrState
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if at < p.State().Cursor {
		db := maps.Clone(p.initial)
		r, err := p.program.Restore(p.start, 1, db)
		if err != nil {
			return nil, err
		}
		p.run, p.values = r, db
	}
	var signals []Signal
	for steps := 0; steps <= len(p.program.events())+1; steps++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if b, ok := p.run.Pending(); ok {
			switch p.State().Phase {
			case Choosing:
				answer := p.route.Answers[b.ID]
				if answer == "" {
					return nil, &Decision{ID: b.ID, Target: b.Target, At: p.State().Cursor, Options: slices.Clone(b.Choices)}
				}
				if err := p.run.Choose(b.Ticket, answer); err != nil {
					return nil, fmt.Errorf("sequence: %s: %w", b.ID, err)
				}
			case Waiting:
				if !p.route.Ready[b.ID] {
					return nil, fmt.Errorf("sequence: offline request %q needs prepared target %q", b.ID, b.Target)
				}
				if err := p.run.Confirm(b.Ticket, true); err != nil {
					return nil, err
				}
			default:
				return nil, ErrState
			}
		}
		var result Result
		var err error
		if skip {
			result, err = p.run.Skip()
		} else {
			result, err = p.run.Advance(at - p.State().Cursor)
		}
		if err != nil {
			return nil, err
		}
		signals = append(signals, result.Signals...)
		if _, pending := p.run.Pending(); !pending && !result.More {
			if p.State().Cursor != at {
				return nil, ErrState
			}
			return signals, nil
		}
	}
	return nil, errors.New("sequence: offline marker budget exhausted")
}

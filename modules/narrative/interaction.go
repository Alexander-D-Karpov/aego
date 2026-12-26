package narrative

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/scene"
)

// Parameter supplies a checked graph input. The graph declares its name and type.
type Parameter = aetext.Field

func BoolParameter(name string, value bool) Parameter {
	return Parameter{Name: name, Value: aetext.Bool(value)}
}
func IntParameter(name string, value int64) Parameter {
	return Parameter{Name: name, Value: aetext.Int(value)}
}
func TextParameter(name string, value string) Parameter {
	return Parameter{Name: name, Value: aetext.String(value)}
}
func FloatParameter(name string, value float32) Parameter {
	return Parameter{Name: name, Value: aetext.Float32(value)}
}

type Trial = dialogue.Trial
type PreviewState = dialogue.State
type RouteStep = dialogue.RouteStep

// Preview runs the supplied route with isolated facts. Action results are selected by edge ID.
func Preview(source []byte, path string, trial Trial, route []RouteStep) (dialogue.State, int, error) {
	doc, err := dialogue.Parse(source, path)
	if err != nil {
		return dialogue.State{}, 0, err
	}
	r, index, err := doc.Graph().Replay(trial, route)
	if r == nil {
		return dialogue.State{}, index, err
	}
	return r.Snapshot(), index, err
}

// Begin validates the entry parameters before allocating a session.
func (s *Service) Begin(owner scene.NodeHandle, ref asset.Ref[asset.Dialogue], entry string, player int, params ...Parameter) (int64, error) {
	return s.StartWith(owner, ref.ID, entry, player, params)
}

// Prompt snapshots the current presentation. Retain its token with the displayed controls.
type Prompt struct {
	Sequence                                            asset.Ref[asset.Sequence]
	Run, Token                                          int64
	Player                                              int
	Node, Phase, Text, Result, Event, Command, Argument string
	Offers                                              []dialogue.Offer
}

func (s *Service) Prompt(owner scene.NodeHandle, run int64) (Prompt, bool) {
	x := s.lookup(owner, run)
	if x == nil {
		return Prompt{}, false
	}
	r := x.run
	p := Prompt{Run: run, Token: x.token, Player: r.Ticket().Player, Node: r.Node(), Phase: string(r.Phase()), Text: r.Text(), Result: r.Result(), Event: r.Event()}
	p.Command, p.Argument = r.Command()
	p.Sequence = asset.NewRef[asset.Sequence](r.Sequence())
	for i := 0; i < r.Count(); i++ {
		o, _ := r.Offer(i)
		p.Offers = append(p.Offers, o)
	}
	return p, true
}

func (s *Service) Advance(owner scene.NodeHandle, run, token, player int64) bool {
	return s.respond(s.lookup(owner, run), token, player, "advance", "", false)
}

func (s *Service) Choose(owner scene.NodeHandle, run, token, player int64, option string) bool {
	return s.respond(s.lookup(owner, run), token, player, "choose", option, false)
}

func (s *Service) Cancel(owner scene.NodeHandle, run, token int64) bool {
	x := s.lookup(owner, run)
	return x != nil && s.respond(x, token, int64(x.run.Ticket().Player), "cancel", "", false)
}

func (s *Service) Resolve(owner scene.NodeHandle, run, token int64, success bool) bool {
	x := s.lookup(owner, run)
	return x != nil && s.respond(x, token, int64(x.run.Ticket().Player), "resolve", "", success)
}

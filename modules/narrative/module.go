// Package narrative connects compiled dialogue graphs to world-owned script and save services.
package narrative

import (
	"errors"
	"fmt"
	"math"

	"aego/asset"
	"aego/contracts/scriptevents"
	"aego/core/ids"
	"aego/engine"
	"aego/engine/module"
	"aego/engine/problems"
	"aego/format/dialogue"
	"aego/scene"
	"aego/script/abi"
	"aego/script/vm"
)

const (
	ID           = "narrative"
	ScriptModule = "aego/dialogue"
	ServiceID    = ID + ".service"
)

type Module struct {
	change, command scriptevents.EventID
}

func New() *Module { return &Module{} }

func (*Module) Info() module.Info {
	return module.Info{ID: ID, Version: engine.Version, Builtin: true, Requires: []string{"script"}, DisplayName: "Dialogue", DocsIcon: "panel.game", DocsOrder: 47, Codes: []string{asset.CodeDialogue}}
}

func (m *Module) Register(r *module.Registry) error {
	registerDocs(r)
	r.Validator(string(asset.ArtDialogue), validate)
	m.change = r.ScriptEvent(scriptevents.Event{Name: "OnDialogue", Params: []abi.TypeRef{abi.T(abi.Int), abi.T(abi.Int), abi.T(abi.String), abi.T(abi.String)}, Names: []string{"run", "token", "phase", "point"}, Doc: "OnDialogue receives the current presentation token, phase and graph node ID on the owner."})
	m.command = r.ScriptEvent(scriptevents.Event{Name: "OnDialogueCommand", Params: []abi.TypeRef{abi.T(abi.Int), abi.T(abi.Int), abi.T(abi.String), abi.T(abi.String)}, Names: []string{"run", "token", "command", "argument"}, Doc: "OnDialogueCommand requests a named operation. Confirm it with dialogue.Resolve on this owner."})
	r.SaveSection(ID, saveSection{})
	r.System(engine.SystemDesc{ID: ID + ".step", Phase: engine.PhasePrePhysics, Before: []string{engine.AnchorIntents}, Scope: engine.ScopePlay, System: stepSystem{}})
	if r.Bindings() != nil {
		installScript(r.ScriptModule(ScriptModule))
	}
	return nil
}

func validate(c *module.AssetCheck) []problems.Diagnostic {
	g, err := dialogue.Decode(c.Source, c.Path)
	if err == nil && !g.Screen().IsZero() {
		src, ok := c.Data.(interface {
			UIDocument(ids.AssetID) ([]byte, bool)
		})
		if !ok {
			err = errors.New("no screen resolver")
		} else if _, ok := src.UIDocument(g.Screen()); !ok {
			err = fmt.Errorf("missing screen %s", g.Screen().String())
		}
	}
	if err == nil {
		return nil
	}
	return []problems.Diagnostic{{Code: asset.CodeDialogue, Severity: problems.Error, BlocksPlay: true, Message: err.Error()}}
}

func (m *Module) AttachWorld(c *module.AttachContext) error {
	if c.Play && c.World != nil && c.Scene != nil {
		c.World.SetService(ServiceID, &Service{sc: c.Scene, world: c.World, module: m})
	}
	return nil
}

func (m *Module) DetachWorld(c *module.AttachContext) {
	if c.World != nil && c.Play {
		if s := Of(c.World); s != nil {
			s.sessions = [4]session{}
			s.sc = nil
			s.world = nil
		}
		c.World.RemoveService(ServiceID)
	}
}

type session struct {
	owner  scene.NodeHandle
	asset  ids.AssetID
	graph  *dialogue.Graph
	run    *dialogue.Run
	token  int64
	notify bool
}

type Service struct {
	world        *engine.World
	sc           *scene.Scene
	module       *Module
	runs, tokens int64
	sessions     [4]session
}

func Of(w *engine.World) *Service {
	if w == nil {
		return nil
	}
	s, _ := engine.ServiceOf[*Service](w, ServiceID)
	return s
}

func (s *Service) load(id ids.AssetID) (*dialogue.Graph, error) {
	src, ok := s.sc.Resolver().(dialogue.Source)
	if !ok {
		return nil, errors.New("dialogue: no prepared graph resolver")
	}
	load := func() (*dialogue.Graph, error) {
		data, ok := src.Dialogue(id)
		if !ok {
			return nil, fmt.Errorf("dialogue: graph %s is missing", id.String())
		}
		return dialogue.Decode(data, id.String())
	}
	if cache, ok := src.(asset.Decoder); ok {
		value, err := cache.Decoded(id, "narrative.graph", func() (any, error) { return load() })
		if err != nil {
			return nil, err
		}
		graph, ok := value.(*dialogue.Graph)
		if !ok || graph == nil {
			return nil, fmt.Errorf("dialogue: invalid cached graph %s", id.String())
		}
		return graph, nil
	}
	return load()
}

func (s *Service) Start(owner scene.NodeHandle, id ids.AssetID, entry string, player int) (int64, error) {
	if s == nil || s.sc == nil || !s.sc.IsAlive(owner) || uint(player) >= uint(len(s.sessions)) {
		return 0, dialogue.ErrStale
	}
	x := &s.sessions[player]
	if x.run != nil && !x.run.Done() && s.sc.IsAlive(x.owner) {
		return 0, fmt.Errorf("dialogue: player %d is busy", player)
	}
	if s.runs == math.MaxInt64 || s.tokens == math.MaxInt64 {
		return 0, errors.New("dialogue: session limit")
	}
	graph, err := s.load(id)
	if err != nil {
		return 0, err
	}
	r, err := graph.Start(entry, s.runs+1, s.tokens+1, player)
	if err != nil {
		return 0, err
	}
	s.runs++
	s.tokens++
	*x = session{owner, id, graph, r, s.tokens, true}
	return s.runs, nil
}

func (s *Service) lookup(owner scene.NodeHandle, id int64) *session {
	if s == nil || s.sc == nil || !s.sc.IsAlive(owner) {
		return nil
	}
	for i := range s.sessions {
		x := &s.sessions[i]
		if x.run != nil && x.owner == owner && x.run.Ticket().Run == id {
			return x
		}
	}
	return nil
}

func (s *Service) respond(x *session, token, player int64, op string, arg string, ok bool) bool {
	if x == nil || x.run.Done() || x.token != token || s.tokens == math.MaxInt64 {
		return false
	}
	r := x.run
	t := r.Ticket()
	if int64(t.Player) != player {
		return false
	}
	var err error
	switch op {
	case "choose":
		err = r.Choose(t, arg)
	case "advance":
		err = r.Advance(t)
	case "resolve":
		err = r.Resolve(t, ok)
	case "cancel":
		err = r.Cancel(t)
	default:
		return false
	}
	if err != nil && r.Phase() != dialogue.Failed {
		return false
	}
	s.tokens++
	x.token = s.tokens
	x.notify = true
	return err == nil
}

type stepSystem struct{}

func (stepSystem) Run(c *engine.Context) {
	if s := Of(c.World); s != nil {
		s.publish()
	}
}

// Emit queues typed callbacks. Scripting dispatches them after this traversal.
func (s *Service) publish() {
	for i := range s.sessions {
		x := &s.sessions[i]
		if x.run == nil {
			continue
		}
		if !s.sc.IsAlive(x.owner) {
			*x = session{}
			continue
		}
		if !x.notify || !s.sc.EffectiveEnabled(x.owner) {
			continue
		}
		sink, _ := engine.ServiceOf[scriptevents.Sink](s.world, scriptevents.ServiceID)
		pool, ok := sink.(scriptevents.Strings)
		event := s.module.change
		first, second := string(x.run.Phase()), x.run.Node()
		if x.run.Phase() == dialogue.Command {
			event = s.module.command
			first, second = x.run.Command()
			listener, yes := sink.(scriptevents.Listener)
			if !ok || !yes || !listener.ListensOn(x.owner, event) {
				s.respond(x, x.token, int64(i), "resolve", "", false)
				continue
			}
		}
		if !ok {
			continue
		}
		x.notify = false
		sink.Emit(x.owner, event, []vm.Value{vm.Int(x.run.Ticket().Run), vm.Int(x.token), pool.Intern(first), pool.Intern(second)})
	}
}

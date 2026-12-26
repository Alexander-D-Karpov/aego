// Package narrative connects compiled dialogue graphs to world-owned script and save services.
package narrative

import (
	"errors"
	"fmt"
	"math"

	"go.akarpov.ru/aego/asset"
	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/contracts/portrait"
	"go.akarpov.ru/aego/contracts/scriptcall"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/format/uidoc"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/frame"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/vm"
)

const (
	ID           = "narrative"
	ScriptModule = "aego/dialogue"
	ServiceID    = ID + ".service"
)

type Module struct {
	change, command, sequence scriptevents.EventID
}

func New() *Module { return &Module{} }

func (*Module) IconDir() string { return "modules/narrative/res/icons/src" }

func (*Module) Info() module.Info {
	return module.Info{ID: ID, Version: engine.Version, Builtin: true, Requires: []string{"script"}, DisplayName: "Dialogue", DocsIcon: "cat.narrative", DocsOrder: 47, Codes: []string{asset.CodeDialogue, asset.CodeSequence, asset.CodeVideo, asset.CodeRecording}}
}

func (m *Module) Register(r *module.Registry) error {
	registerDocs(r)
	readingSettings(r)
	r.Validator(string(asset.ArtDialogue), validate)
	r.Validator(string(asset.ArtSequence), validateSequence)
	m.change = r.ScriptEvent(scriptevents.Event{Name: "OnDialogue", Params: []abi.TypeRef{abi.T(abi.Int), abi.T(abi.Int), abi.T(abi.String), abi.T(abi.String)}, Names: []string{"run", "token", "phase", "point"}, Doc: "OnDialogue receives the current presentation token, phase and graph node ID on the owner."})
	m.command = r.ScriptEvent(scriptevents.Event{Name: "OnDialogueCommand", Params: []abi.TypeRef{abi.T(abi.Int), abi.T(abi.Int), abi.T(abi.String), abi.T(abi.String)}, Names: []string{"run", "token", "command", "argument"}, Doc: "OnDialogueCommand requests a named operation. Confirm it with dialogue.Resolve on this owner."})
	m.sequence = r.ScriptEvent(scriptevents.Event{Name: "OnSequence", Params: []abi.TypeRef{abi.T(abi.Int), abi.T(abi.Int), abi.T(abi.String), abi.T(abi.String)}, Names: []string{"run", "token", "phase", "target"}, Doc: "OnSequence delivers a choice, external request, failure, signal or terminal result to its owner."})
	r.SaveSection(ID, saveSection{})
	r.SaveSection(sequenceSectionID, sequenceSection{})
	r.System(engine.SystemDesc{ID: ID + ".display", Phase: engine.PhaseInput, Scope: engine.ScopePlay, Pause: engine.PauseAlwaysUnbarred, System: displaySystem{}})
	r.System(engine.SystemDesc{ID: ID + ".step", Phase: engine.PhasePrePhysics, Before: []string{engine.AnchorIntents}, Scope: engine.ScopePlay, System: stepSystem{}})
	r.System(engine.SystemDesc{ID: ID + ".present", Phase: engine.PhaseRenderPrepare, Before: []string{frame.SystemTransform}, Scope: engine.ScopePlay, Pause: engine.PauseAlways, System: presentSystem{}})
	if r.Bindings() != nil {
		installScript(r.ScriptModule(ScriptModule))
		installSequence(r.ScriptModule("aego/sequence"))
		installVideo(r.ScriptModule("aego/video"))
	}
	return nil
}

func validate(c *module.AssetCheck) []problems.Diagnostic {
	g, err := dialogue.Decode(c.Source, c.Path)
	if err == nil {
		err = CheckDialogueLinks(g, c.ID, c.Data)
	}
	if err == nil && !g.Screen().IsZero() {
		src, ok := c.Data.(uidoc.Source)
		if !ok {
			err = errors.New("no screen resolver")
		} else if p, required := g.Presenter(); required {
			var t *uidoc.Template
			t, err = uidoc.Expand(g.Screen(), src)
			if err == nil {
				err = checkRoles(p, t)
			}
		} else if _, ok := src.UIDocument(g.Screen()); !ok {
			err = fmt.Errorf("missing screen %s", g.Screen().String())
		}
	}
	if err == nil {
		err = checkPresentationAssets(g, c.Data)
	}
	subject := problems.Subject{Asset: c.ID, File: c.Path, Kind: problems.SubjectAsset}
	if err != nil {
		return []problems.Diagnostic{{Code: asset.CodeDialogue, Severity: problems.Error, BlocksPlay: true, Subject: subject, Message: err.Error()}}
	}
	var findings []problems.Diagnostic
	for _, msg := range g.Warnings() {
		subject.Field = msg
		findings = append(findings, problems.Diagnostic{Code: asset.CodeDialogue, Severity: problems.Warning, Subject: subject, Message: msg})
	}
	return findings
}

func (m *Module) AttachWorld(c *module.AttachContext) error {
	if c.Play && c.World != nil && c.Scene != nil {
		s := &Service{sc: c.Scene, world: c.World, module: m}
		c.World.SetService(ServiceID, s)
		c.World.SetView(cinematic.ServiceID, cinematic.Layer(&s.frame))
		c.World.SetView(cinematic.VideoID, cinematic.Pictures(s))
		c.World.SetView(portrait.ServiceID, portrait.Source(s))
		c.World.SetView(access.DialogueCaptions, access.CaptionSource(s))
	}
	return nil
}

func (m *Module) DetachWorld(c *module.AttachContext) {
	if c.World != nil && c.Play {
		if s := Of(c.World); s != nil {
			s.completeAll()
			s.silence()
			s.sessions = [4]session{}
			s.resetPresentation()
			s.director = director{}
			s.sc = nil
			s.world = nil
		}
		c.World.RemoveService(cinematic.ServiceID)
		c.World.RemoveService(cinematic.VideoID)
		c.World.RemoveService(access.DialogueCaptions)
		c.World.RemoveService(portrait.ServiceID)
		c.World.RemoveService(ServiceID)
	}
}

type session struct {
	// A saved streamed actor is unavailable until its placement activates.
	pendingLevel, pendingOwner ids.NodeID
	pendingTicks               int
	lineTicks                  int64
	owner                      scene.NodeHandle
	asset                      ids.AssetID
	graph                      *dialogue.Graph
	run                        *dialogue.Run
	token                      int64
	completion, dispatchedBy   uint64
	notify                     bool
	revision                   uint64
}

type Service struct {
	world              *engine.World
	sc                 *scene.Scene
	module             *Module
	runs, tokens       int64
	sessions           [4]session
	voices             [4]performance
	director           director
	frame              FilmFrame
	movies             movieDeck
	samples            []sequence.Sample
	requests, sounding []liveCue
	overdub            bool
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
		return graph, CheckDialogueLinks(graph, id, src)
	}
	graph, err := load()
	if err == nil {
		err = CheckDialogueLinks(graph, id, src)
	}
	return graph, err
}

func (s *Service) facts() dialogue.Facts {
	f, _ := engine.ServiceOf[dialogue.Facts](s.world, persistence.ServiceID)
	return f
}

func (s *Service) factRevision() uint64 {
	if f, ok := s.facts().(interface{ FactRevision() uint64 }); ok {
		return f.FactRevision()
	}
	return 0
}

func (s *Service) Start(owner scene.NodeHandle, id ids.AssetID, entry string, player int) (int64, error) {
	return s.StartWith(owner, id, entry, player, nil)
}

func (s *Service) StartWith(owner scene.NodeHandle, id ids.AssetID, entry string, player int, params []aetext.Field) (int64, error) {
	if s == nil || s.sc == nil || !s.sc.IsAlive(owner) || uint(player) >= uint(len(s.sessions)) {
		return 0, dialogue.ErrStale
	}
	graph, err := s.load(id)
	if err != nil {
		return 0, err
	}
	return s.startGraph(owner, id, graph, entry, player, params)
}

func (s *Service) startGraph(owner scene.NodeHandle, id ids.AssetID, graph *dialogue.Graph, entry string, player int, params []aetext.Field) (int64, error) {
	if uint(player) >= uint(len(s.sessions)) {
		return 0, dialogue.ErrStale
	}
	x := &s.sessions[player]
	if x.run != nil && !x.run.Done() && s.sc.IsAlive(x.owner) {
		return 0, fmt.Errorf("dialogue: player %d is busy", player)
	}
	if s.runs == math.MaxInt64 || s.tokens == math.MaxInt64 {
		return 0, errors.New("dialogue: session limit")
	}
	if err := s.checkView(owner, graph, player); err != nil {
		return 0, err
	}
	r, err := graph.StartWith(entry, s.runs+1, s.tokens+1, player, s.facts(), params)
	if err != nil {
		return 0, err
	}
	s.runs++
	s.tokens++
	s.complete(x)
	s.stopVoice(player)
	*x = session{owner: owner, asset: id, graph: graph, run: r, token: s.tokens, notify: true, revision: s.factRevision()}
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

// Transfer reissues an existing line or choice without replaying the path to it.
func (s *Service) Transfer(owner scene.NodeHandle, id, token int64, from, to int) bool {
	x := s.lookup(owner, id)
	if x == nil || x.token != token || x.run.Ticket().Player != from || from == to || uint(to) >= uint(len(s.sessions)) || s.tokens == math.MaxInt64 {
		return false
	}
	if phase := x.run.Phase(); phase != dialogue.Line && phase != dialogue.Choice {
		return false
	}
	next := &s.sessions[to]
	if next.run != nil && !next.run.Done() && s.sc.IsAlive(next.owner) {
		return false
	}
	if s.checkView(owner, x.graph, to) != nil {
		return false
	}
	state := x.run.Snapshot()
	state.Player = to
	run, err := x.graph.RestoreWith(state, s.tokens+1, s.facts())
	if err != nil {
		return false
	}
	s.tokens++
	s.complete(next)
	s.stopVoice(to)
	s.voices[to], s.voices[from] = s.voices[from], performance{}
	if s.voices[to].token != 0 {
		s.voices[to].token = s.tokens
	}
	*next = *x
	next.run, next.token, next.notify, next.revision = run, s.tokens, true, s.factRevision()
	*x = session{}
	return true
}

func (s *Service) respond(x *session, token, player int64, op string, arg string, ok bool) bool {
	return s.input(x, token, player, op, arg, ok, aetext.Value{})
}

func (s *Service) Deliver(owner scene.NodeHandle, id, token, player int64, event string, value aetext.Value) bool {
	return s.input(s.lookup(owner, id), token, player, "signal", event, false, value)
}

func (s *Service) input(x *session, token, player int64, op string, arg string, ok bool, payload aetext.Value) bool {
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
	case "signal":
		err = r.Deliver(t, arg, payload)
	case "advance":
		err = r.Advance(t)
	case "resolve":
		if x.notify || !s.currentHandler(x) {
			return false
		}
		err = r.Resolve(t, ok)
	case "reject":
		err = r.Resolve(t, false)
	case "cancel":
		err = r.Cancel(t)
	default:
		return false
	}
	if err != nil && err != dialogue.ErrChanged && r.Phase() != dialogue.Failed {
		return false
	}
	s.tokens++
	s.stopVoice(t.Player)
	x.token = s.tokens
	x.lineTicks = 0
	x.revision = s.factRevision()
	x.notify = true
	if r.Done() {
		s.complete(x)
	}
	return err == nil
}

func (s *Service) scriptGeneration() uint64 {
	if caller, ok := engine.ServiceOf[scriptcall.Caller](s.world, scriptcall.ServiceID); ok {
		return caller.Generation()
	}
	return 0
}

func (s *Service) currentHandler(x *session) bool {
	listener, ok := engine.ServiceOf[scriptevents.Listener](s.world, scriptevents.ServiceID)
	return ok && x.dispatchedBy == s.scriptGeneration() && listener.ListensOn(x.owner, s.module.command)
}

func (s *Service) rejectCommand(x *session, player int) {
	s.respond(x, x.token, int64(player), "reject", "", false)
}

type stepSystem struct{}

func (stepSystem) Run(c *engine.Context) {
	if s := Of(c.World); s != nil {
		s.stepSequences(c.Dt)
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
		if !x.pendingLevel.IsZero() {
			// Each placement queues its child for the next tick. Barriers consume no ticks.
			if s.sc.Handle(x.pendingLevel).IsZero() && x.pendingTicks < persistence.MaxLevelDepth+1 {
				x.pendingTicks++
				continue
			}
			h := s.sc.Handle(x.pendingOwner)
			if !s.sc.IsAlive(h) || s.levelOf(h) != x.pendingLevel || !x.run.Done() && s.checkView(h, x.graph, i) != nil {
				s.complete(x)
				s.stopVoice(i)
				*x = session{}
				continue
			}
			x.owner, x.pendingLevel, x.pendingOwner, x.pendingTicks = h, ids.NodeID{}, ids.NodeID{}, 0
		}
		if !s.sc.IsAlive(x.owner) {
			s.complete(x)
			s.stopVoice(i)
			*x = session{}
			continue
		}
		if !s.sc.EffectiveEnabled(x.owner) {
			if s.voices[i].token != 0 {
				s.stopVoice(i)
				s.voices[i].token = x.token
			}
			continue
		}
		if x.run.Phase() == dialogue.Choice && s.tokens < math.MaxInt64 {
			if rev := s.factRevision(); rev != x.revision {
				changed, err := x.run.Refresh(x.run.Ticket())
				x.revision = s.factRevision()
				if changed || err != nil {
					s.tokens++
					x.token = s.tokens
					x.notify = true
				}
			}
		}
		if !x.notify && x.run.Phase() == dialogue.Command && !s.currentHandler(x) {
			s.rejectCommand(x, i)
			continue
		}
		// Input already ran this tick. Newly presented choices get their full first tick.
		if !x.notify && !x.run.Done() && s.tokens < math.MaxInt64 {
			ticket := x.run.Ticket()
			phase := x.run.Phase()
			if (phase == dialogue.Line || phase == dialogue.Choice && !x.run.CurrentSpeaker().Portrait.Animation.IsZero()) && x.lineTicks < maxLineTicks {
				x.lineTicks++
			}
			err := x.run.Tick(ticket)
			if err != nil || x.run.Ticket() != ticket {
				s.tokens++
				x.token = s.tokens
				x.lineTicks = 0
				x.notify = true
			}
		}
		if x.run.Done() {
			s.complete(x)
		}
		s.present(i)
		if !x.notify {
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
				s.rejectCommand(x, i)
				continue
			}
			x.dispatchedBy = s.scriptGeneration()
		}
		if !ok {
			continue
		}
		x.notify = false
		sink.Emit(x.owner, event, []vm.Value{vm.Int(x.run.Ticket().Run), vm.Int(x.token), pool.Intern(first), pool.Intern(second)})
	}
}

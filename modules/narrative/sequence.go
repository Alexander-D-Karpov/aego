package narrative

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/vm"
)

const sequenceSectionID = ID + ".sequences"
const sequenceSlots = 4

type Binding struct {
	Role   string
	Target scene.NodeHandle
}

type performanceSlot struct {
	id                           int64
	owner                        scene.NodeHandle
	asset                        ids.AssetID
	score                        *sequence.Program
	roles                        []Binding
	run                          *sequence.Run
	fraction                     float64
	debt                         media.Tick
	skip, stop, prepared, paused bool
	fault                        string
	token, dialogueRun           int64
}

type director struct {
	last, token int64
	slots       [sequenceSlots]performanceSlot
}

func (s *Service) score(id ids.AssetID) (*sequence.Program, error) {
	src, ok := s.sc.Resolver().(sequence.Source)
	if !ok {
		return nil, errors.New("sequence: prepared timeline source unavailable")
	}
	load := func() (*sequence.Program, error) {
		data, ok := src.Sequence(id)
		if !ok {
			return nil, fmt.Errorf("sequence: missing timeline %s", id.String())
		}
		return sequence.Decode(data, id.String())
	}
	if cache, ok := src.(asset.Decoder); ok {
		v, err := cache.Decoded(id, "narrative.timeline", func() (any, error) { return load() })
		if err != nil {
			return nil, err
		}
		p, ok := v.(*sequence.Program)
		if !ok {
			return nil, errors.New("sequence: unexpected cached timeline type")
		}
		return LinkSequence(p, id, src)
	}
	p, err := load()
	if err != nil {
		return nil, err
	}
	return LinkSequence(p, id, src)
}

func (s *Service) matches(h scene.NodeHandle, role string) bool { return MatchesRole(s.sc, h, role) }

// Binding, restore and sampling can all run before the current transform pass.
func enabledRole(sc *scene.Scene, h scene.NodeHandle) bool {
	if sc == nil || h.IsZero() {
		return false
	}
	for node := h; !node.IsZero(); node = sc.Parent(node) {
		if !sc.IsAlive(node) || !sc.Enabled(node) {
			return false
		}
	}
	return true
}

// MatchesRole validates both editor bindings and runtime targets without changing the scene.
func MatchesRole(sc *scene.Scene, h scene.NodeHandle, role string) bool {
	if !enabledRole(sc, h) {
		return false
	}
	var name string
	switch role {
	case "shot":
		if isVirtual(sc, h) {
			return true
		}
		fallthrough
	case "output":
		name = "engine.Camera2D"
	case "screen":
		name = "gameui.UIRoot"
	default:
		return true
	}
	t, ok := sc.Registry().ByName(name)
	if !ok {
		return false
	}
	_, ok = sc.GetByType(h, t.ID)
	return ok
}

func (s *Service) bindRoles(p *sequence.Program, targets []Binding) ([]Binding, error) {
	roles := p.Roles()
	if len(targets) > len(roles) {
		return nil, errors.New("sequence: unexpected role binding")
	}
	found := map[string]scene.NodeHandle{}
	for _, b := range targets {
		if _, ok := found[b.Role]; ok {
			return nil, fmt.Errorf("sequence: role %q bound more than once", b.Role)
		}
		found[b.Role] = b.Target
	}
	out := make([]Binding, 0, len(roles))
	for _, role := range roles {
		h, ok := found[role.ID]
		delete(found, role.ID)
		if !ok && role.Kind == "sequence" {
			continue
		}
		if !ok || !s.matches(h, role.Kind) {
			if role.Optional {
				continue
			}
			return nil, fmt.Errorf("sequence: missing or incompatible %s role %q", role.Kind, role.ID)
		}
		out = append(out, Binding{Role: role.ID, Target: h})
	}
	if len(found) != 0 {
		return nil, errors.New("sequence: unknown binding")
	}
	return out, nil
}

func (x *performanceSlot) active() bool {
	if x.run == nil {
		return false
	}
	phase := x.run.Snapshot().Phase
	return phase != sequence.Cancelled && phase != sequence.Completed
}

func (s *Service) PlaySequence(owner scene.NodeHandle, id ids.AssetID, quest, attempt string, targets []Binding) (int64, error) {
	return s.createSequence(owner, id, quest, attempt, targets, false)
}

func (s *Service) createSequence(owner scene.NodeHandle, id ids.AssetID, quest, attempt string, targets []Binding, prepared bool) (int64, error) {
	if s == nil || s.sc == nil || !s.sc.IsAlive(owner) || id.IsZero() || s.director.last == math.MaxInt64 {
		return 0, errors.New("sequence: invalid owner or resource")
	}
	slot := -1
	for i := range s.director.slots {
		x := &s.director.slots[i]
		if !x.active() {
			if slot < 0 || x.id < s.director.slots[slot].id {
				slot = i
			}
		} else if x.owner == owner {
			return 0, errors.New("sequence: owner is already playing")
		}
	}
	if slot < 0 {
		return 0, errors.New("sequence: concurrent playback limit exceeded")
	}
	p, err := s.score(id)
	if err != nil {
		return 0, err
	}
	var bindings []Binding
	if !prepared {
		bindings, err = s.bindRoles(p, targets)
		if err != nil {
			return 0, err
		}
	}
	next := s.director.last + 1
	key := sequence.Identity{Story: id.String(), Quest: quest, Attempt: attempt, Run: strconv.FormatInt(next, 10)}
	r, err := p.New(key, uint64(s.world.ID()), s.facts())
	if err != nil {
		return 0, err
	}
	s.director.last = next
	s.director.slots[slot] = performanceSlot{id: next, owner: owner, asset: id, score: p, roles: bindings, run: r, prepared: prepared}
	return next, nil
}

func (s *Service) bindSequence(owner scene.NodeHandle, id int64, role string, target scene.NodeHandle) bool {
	x := s.showing(owner, id)
	if x == nil || !x.prepared || x.stop {
		return false
	}
	for _, r := range x.score.Roles() {
		if r.ID != role {
			continue
		}
		if !s.matches(target, r.Kind) {
			return false
		}
		bindings := slices.Clone(x.roles)
		for i := range bindings {
			if bindings[i].Role == role {
				bindings[i].Target = target
				x.roles = bindings
				return true
			}
		}
		x.roles = append(bindings, Binding{role, target})
		return true
	}
	return false
}
func (s *Service) startPrepared(owner scene.NodeHandle, id int64) error {
	x := s.showing(owner, id)
	if x == nil || !x.prepared || x.stop {
		return sequence.ErrStale
	}
	roles, err := s.bindRoles(x.score, x.roles)
	if err != nil {
		return err
	}
	x.roles = roles
	x.prepared = false
	return nil
}

func (s *Service) showing(owner scene.NodeHandle, id int64) *performanceSlot {
	if s == nil || s.sc == nil || id <= 0 || !s.sc.IsAlive(owner) {
		return nil
	}
	for i := range s.director.slots {
		x := &s.director.slots[i]
		if x.id == id && x.owner == owner {
			return x
		}
	}
	return nil
}

// SequenceFrame reconstructs current presentation without dispatching events.
func (s *Service) SequenceFrame(owner scene.NodeHandle, id int64, dst []sequence.Sample) []sequence.Sample {
	x := s.showing(owner, id)
	if x == nil || !x.active() || x.prepared {
		return dst[:0]
	}
	samples := x.score.Evaluate(dst, x.run.Snapshot().Cursor)
	return slices.DeleteFunc(samples, func(v sequence.Sample) bool {
		for _, b := range x.roles {
			if b.Role == v.Role {
				return !s.sc.IsAlive(b.Target)
			}
		}
		return true
	})
}

func (s *Service) SequenceState(owner scene.NodeHandle, id int64) (sequence.State, bool) {
	if x := s.showing(owner, id); x != nil {
		return x.run.Snapshot(), true
	}
	return sequence.State{}, false
}

// ControlSequence queues timeline movement. Consequences are applied by stepSequences at the fixed boundary.
func (s *Service) ControlSequence(owner scene.NodeHandle, id, token int64, verb, value string) bool {
	x := s.showing(owner, id)
	if x == nil || !x.active() || x.stop {
		return false
	}
	if verb == "cancel" {
		x.stop = true
		return true
	}
	if x.prepared {
		return false
	}
	switch verb {
	case "pause", "resume":
		if x.run.Snapshot().Phase != sequence.Playing || x.fault != "" {
			return false
		}
		x.paused = verb == "pause"
		return true
	case "skip":
		if x.run.Snapshot().Phase != sequence.Playing || x.fault != "" {
			return false
		}
		x.paused = false
		x.skip = true
		return true
	}
	if token <= 0 || x.token != token {
		return false
	}
	if x.fault != "" {
		if verb != "retry" {
			return false
		}
		x.fault = ""
		x.token = 0
		return true
	}
	b, ok := x.run.Pending()
	if !ok {
		return false
	}
	if x.dialogueRun != 0 {
		if child := s.lookup(owner, x.dialogueRun); child != nil && !child.run.Done() {
			return false
		}
	}
	var err error
	switch verb {
	case "choose":
		err = x.run.Choose(b.Ticket, value)
	case "accept", "fail":
		err = x.run.Confirm(b.Ticket, verb == "accept")
	case "retry":
		err = x.run.Retry(b.Ticket)
	default:
		return false
	}
	if err != nil {
		return false
	}
	x.token, x.dialogueRun = 0, 0
	return true
}

func (s *Service) sequenceEvent(x *performanceSlot, phase, target string) {
	sink, _ := engine.ServiceOf[scriptevents.Sink](s.world, scriptevents.ServiceID)
	pool, ok := sink.(scriptevents.Strings)
	if !ok {
		return
	}
	sink.Emit(x.owner, s.module.sequence, []vm.Value{vm.Int(x.id), vm.Int(x.token), pool.Intern(phase), pool.Intern(target)})
}

func (x *performanceSlot) ticks(dt float64) media.Tick {
	duration := x.fraction + float64(media.Second)*dt
	whole := math.Round(duration)
	x.fraction = duration - whole
	return media.Tick(whole)
}

type displaySystem struct{}

// Sample once per frame. Only a fixed tick may consume an event, pay a reward or finish the run.
func (displaySystem) Run(c *engine.Context) {
	t := c.Time
	if t == nil || t.Barrier() || t.ManualPaused() {
		return
	}
	s := Of(c.World)
	if s == nil {
		return
	}
	for i := range s.director.slots {
		x := &s.director.slots[i]
		if x.run == nil || !x.score.Unscaled() || x.paused || x.prepared || x.stop || x.skip || x.token != 0 || x.fault != "" {
			continue
		}
		st := x.run.Snapshot()
		if st.Phase != sequence.Playing || st.Skip {
			continue
		}
		remaining := x.run.AdvanceDisplay(x.ticks(c.Unscaled))
		// A low scale can span several render frames before the next tick. A stopped world accrues no catch-up.
		if !t.Paused() && t.Scale() > 0 {
			x.debt = min(media.Second, x.debt+remaining)
		}
	}
}

func (s *Service) stepSequences(dt float64) {
	for i := range s.director.slots {
		x := &s.director.slots[i]
		if x.run == nil {
			continue
		}
		if !s.sc.IsAlive(x.owner) {
			*x = performanceSlot{}
			continue
		}
		if !x.active() {
			continue
		}
		if !x.stop {
			for _, b := range x.roles {
				if !s.sc.IsAlive(b.Target) && !x.score.OptionalRole(b.Role) {
					x.stop = true
					break
				}
			}
		}
		if x.stop {
			if x.dialogueRun != 0 {
				if child := s.lookup(x.owner, x.dialogueRun); child != nil && !child.run.Done() {
					s.Cancel(x.owner, x.dialogueRun, child.token)
				}
			}
			x.run.Cancel()
			x.token, x.dialogueRun = 0, 0
			x.fault = ""
			x.skip, x.stop, x.paused, x.prepared = false, false, false, false
			x.debt = 0
			s.sequenceEvent(x, string(sequence.Cancelled), "")
			continue
		}
		if x.token != 0 || x.paused || x.prepared {
			continue
		}
		st := x.run.Snapshot()
		if st.Phase == sequence.Playing && x.fault == "" {
			var out sequence.Result
			var err error
			switch {
			case x.skip:
				x.skip = false
				out, err = x.run.Skip()
			case x.debt > 0:
				out, err = x.run.Advance(x.debt)
			case x.score.Unscaled() && !s.world.Time.ManualPaused():
				out, err = x.run.Advance(0)
			default:
				out, err = x.run.Advance(x.ticks(dt))
			}
			x.debt = out.Remaining
			for _, sig := range out.Signals {
				if sig.Actor == "" {
					if !s.world.Replaying() {
						s.sequenceEvent(x, "signal", sig.Target)
					}
					continue
				}
				if sig.Presentation && s.world.Replaying() {
					continue
				}
				if sink, ok := engine.ServiceOf[cinematic.Animation](s.world, cinematic.AnimationService); ok {
					for _, b := range x.roles {
						if sig.Actor == b.Role && enabledRole(s.sc, b.Target) {
							sink.QueueClipEvent(b.Target, sig.Target, float32(sig.Value.Float), sig.Presentation)
							break
						}
					}
				}
			}
			if err != nil {
				x.fault = err.Error()
			}
			if out.Finished {
				s.sequenceEvent(x, string(sequence.Completed), "")
				continue
			}
		}
		barrier, ok := x.run.Pending()
		if ok || x.fault != "" {
			if s.director.token == math.MaxInt64 {
				x.stop = true
				continue
			}
			s.director.token++
			x.token = s.director.token
			if x.fault != "" {
				s.sequenceEvent(x, "error", x.fault)
			} else {
				s.sequenceEvent(x, string(x.run.Snapshot().Phase), barrier.Target)
			}
		}
	}
}

// StartRequestedDialogue consumes a linked request once and leaves the timeline waiting for its named result.
func (s *Service) StartRequestedDialogue(owner scene.NodeHandle, run, token int64, player int) (int64, error) {
	x := s.showing(owner, run)
	if x == nil || token <= 0 || x.token != token || x.dialogueRun != 0 || x.stop || x.run.Snapshot().Phase != sequence.Waiting {
		return 0, sequence.ErrStale
	}
	b, ok := x.run.Pending()
	if !ok || b.Dialogue.IsZero() {
		return 0, sequence.ErrStale
	}
	graph, err := s.load(b.Dialogue)
	if err != nil {
		return 0, err
	}
	name, ok := graph.EntryName(b.Target)
	if !ok {
		return 0, fmt.Errorf("sequence: missing entry %q on marker %q", b.Target, b.ID)
	}
	id, err := s.startGraph(owner, b.Dialogue, graph, name, player, nil)
	if err == nil {
		x.dialogueRun = id
	}
	return id, err
}

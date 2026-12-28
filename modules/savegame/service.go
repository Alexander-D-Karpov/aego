package savegame

import (
	"fmt"

	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

// Global is shared by script commands and the narrative interpreter.
func (s *Service) Global(key string) (aetext.Value, bool) { return s.m.Global(key) }

func (s *Service) FactRevision() uint64 { return s.m.factRevision }

// ApplyFacts validates a whole instant transition before publishing any assignments.
func (s *Service) ApplyFacts(changes []aetext.Field) error {
	for _, change := range changes {
		switch change.Value.Kind {
		case aetext.VBool, aetext.VInt, aetext.VFloat, aetext.VString:
		default:
			return fmt.Errorf("save: unsupported fact %q", change.Name)
		}
		if v, ok := s.Global(change.Name); ok && v.Kind != change.Value.Kind && !(v.Kind == aetext.VInt && change.Value.Kind == aetext.VFloat) {
			return fmt.Errorf("save: inconsistent fact type for %q", change.Name)
		}
	}
	for _, change := range changes {
		s.m.SetGlobal(change.Name, change.Value)
	}
	return nil
}

type reqKind uint8

const (
	reqSave reqKind = iota
	reqLoad
)

type request struct {
	kind   reqKind
	slot   string
	ticket int64
}

type Service struct {
	m           *Module
	world       *engine.World
	scene       *scene.Scene
	marker      schema.TypeID
	hasMarker   bool
	base        map[ids.NodeID]bool
	writers     map[scene.NodeHandle]*save.Writer
	readers     map[scene.NodeHandle]*save.Reader
	reqs        []request
	writes      [32]writeReceipt
	since       float64
	applied     bool
	capturing   bool
	loadingSlot bool
	pending     *save.Doc
	seats       func(localplay.Session)
	vals        []persistence.ScriptValue
}

var (
	_ persistence.Service = (*Service)(nil)
	_ persistence.Flusher = (*Service)(nil)
)

func NewService(m *Module, w *engine.World, s *scene.Scene) *Service {
	svc := &Service{
		m:       m,
		world:   w,
		scene:   s,
		base:    map[ids.NodeID]bool{},
		writers: map[scene.NodeHandle]*save.Writer{},
		readers: map[scene.NodeHandle]*save.Reader{},
	}
	if td, ok := s.Registry().ByName(MarkerName); ok {
		svc.marker, svc.hasMarker = td.ID, true
	}
	root := s.Root()
	for _, h := range s.PreOrder() {
		if h != root {
			svc.base[s.ID(h)] = true
		}
	}
	return svc
}

func (s *Service) spawner() persistence.Spawner {
	if s.world == nil {
		return nil
	}
	sp, _ := engine.ServiceOf[persistence.Spawner](s.world, persistence.SpawnerID)
	return sp
}

func (s *Service) scripts() persistence.Scripts {
	if s.world == nil {
		return nil
	}
	ps, _ := engine.ServiceOf[persistence.Scripts](s.world, persistence.ScriptsID)
	return ps
}

func (s *Service) sink() scriptevents.Sink {
	if s.world == nil {
		return nil
	}
	sk, _ := engine.ServiceOf[scriptevents.Sink](s.world, scriptevents.ServiceID)
	return sk
}

func (s *Service) host() persistence.Host {
	if h, ok := engine.ServiceOf[persistence.Host](s.world, persistence.HostID); ok {
		return h
	}
	if s.m.eng != nil {
		h, _ := engine.Service[persistence.Host](s.m.eng, persistence.HostID)
		return h
	}
	return nil
}

func (s *Service) marked(h scene.NodeHandle) (*Persist, bool) {
	if !s.hasMarker {
		return nil, false
	}
	p, ok := s.scene.GetByType(h, s.marker)
	if !ok {
		return nil, false
	}
	return (*Persist)(p), true
}

func badSlot(slot string) error {
	return errs.New(errs.PlatformConfig, "slot name may use letters, digits, - and _", log.F("slot", slot))
}

func (s *Service) Save(slot string) error {
	if !save.ValidSlot(slot) {
		return badSlot(slot)
	}
	s.reqs = append(s.reqs, request{kind: reqSave, slot: slot})
	return nil
}

func (s *Service) Load(slot string) error {
	if !save.ValidSlot(slot) {
		return badSlot(slot)
	}
	_, err := s.world.External("save.load/"+slot, func() (int64, error) {
		st := s.m.store()
		if st == nil {
			return 0, errs.New(errs.VFSIO, "saves are not available in this run")
		}
		if !st.Exists(slot) {
			return 0, errs.New(errs.VFSIO, "there is no save in slot "+slot, log.F("slot", slot))
		}
		return 1, nil
	})
	if err != nil {
		return err
	}
	s.reqs = append(s.reqs, request{kind: reqLoad, slot: slot})
	return nil
}

func (s *Service) Checkpoint() error {
	return s.Save(SlotCheckpoint)
}

func (s *Service) SetAutosave(seconds float64) {
	s.m.autosave = max(seconds, 0)
	s.since = 0
}

func (s *Service) Exists(slot string) bool {
	if !save.ValidSlot(slot) {
		return false
	}
	value, _ := s.world.External("save.exists/"+slot, func() (int64, error) {
		if st := s.m.store(); st != nil && st.Exists(slot) {
			return 1, nil
		}
		return 0, nil
	})
	return value == 1
}

func (s *Service) Delete(slot string) error {
	if !save.ValidSlot(slot) {
		return badSlot(slot)
	}
	_, err := s.world.External("save.delete/"+slot, func() (int64, error) {
		st := s.m.store()
		if st == nil {
			return 0, errs.New(errs.VFSIO, "saves are not available in this run")
		}
		return 0, st.Delete(slot)
	})
	return err
}

func (s *Service) Step(dt, real float64) {
	s.m.playtime += dt
	if s.applied {
		clear(s.readers)
		s.applied = false
	}
	if a := s.m.autosave; a > 0 {
		s.since += real
		if s.since >= a {
			s.since = 0
			s.reqs = append(s.reqs, request{kind: reqSave, slot: SlotAutosave})
		}
	}
	s.Flush()
}

func (s *Service) Flush() {
	if len(s.reqs) == 0 {
		return
	}
	reqs := s.reqs
	s.reqs = nil
	for i, r := range reqs {
		if r.kind == reqLoad {
			for _, skipped := range reqs[i+1:] {
				s.completeWrite(skipped.ticket, "cancelled")
			}
			s.read(r.slot)
			return
		}
		s.write(r)
	}
}

func (s *Service) write(r request) {
	if s.world.Replaying() {
		s.Capture(r.slot)
		s.completeWrite(r.ticket, "cancelled")
		return
	}
	finish := func(err error) {
		state := "saved"
		if err != nil {
			state = "failed"
		}
		s.completeWrite(r.ticket, state)
		s.m.finish(Result{Slot: r.slot, Err: err})
	}
	st := s.m.store()
	if st == nil {
		finish(errs.New(errs.VFSIO, "saves are not available in this run"))
		return
	}
	doc, err := s.Capture(r.slot)
	if err != nil {
		finish(err)
		return
	}
	s.m.encode(st, r.slot, doc, finish)
}

func (s *Service) read(slot string) {
	if s.world.Replaying() {
		return
	}
	st, host := s.m.store(), s.host()
	switch {
	case st == nil:
		s.m.finish(Result{Slot: slot, Load: true, Err: errs.New(errs.VFSIO, "saves are not available in this run")})
		return
	case host == nil:
		s.m.finish(Result{Slot: slot, Load: true, Err: errs.New(errs.EngineModule, "this run cannot switch scenes, so it cannot load games")})
		return
	}
	doc, err := st.Load(slot)
	if err == nil {
		err = s.prepareSections(doc)
	}
	if err != nil {
		s.m.finish(Result{Slot: slot, Load: true, Err: err})
		return
	}
	doc.Meta.Name = slot
	m := s.m
	call := func() {
		// A deferred load belongs to its requesting world. After Stop or replacement leave the new world's state and pending load intact.
		if m.eng != nil && Of(s.world) != s {
			return
		}
		m.pending = doc
		if current, ok := engine.ServiceOf[localplay.Handoff](s.world, localplay.ServiceID); ok {
			m.seats = current.KeepSeats()
		}
		if err := host.LoadScene(doc.Meta.Scene); err != nil {
			m.pending = nil
			m.seats = nil
			m.finish(Result{Slot: slot, Load: true, Err: err})
		}
	}
	if m.eng != nil {
		m.eng.Jobs().OnMain(call)
		return
	}
	call()
}

func (s *Service) writerFor(h scene.NodeHandle) *save.Writer {
	w := s.writers[h]
	if w == nil {
		w = save.NewWriter(&aetext.Node{Head: "data"}, s)
		s.writers[h] = w
	}
	return w
}

func (s *Service) readerFor(h scene.NodeHandle) *save.Reader {
	return s.readers[h]
}

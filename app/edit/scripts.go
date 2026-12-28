package edit

import (
	"errors"
	"strconv"
	"time"

	"go.akarpov.ru/aego/app"
	scriptImporter "go.akarpov.ru/aego/asset/importers/script"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/clock"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/debugger"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/reload"
	"go.akarpov.ru/aego/script/runtime"
	"go.akarpov.ru/aego/script/workspace"
)

type scriptHost struct {
	debug         debugger.Session
	scenario      bool
	profileMode   int
	calls         *trace.Calls
	bindings      *bind.Registry
	schema        *schema.Registry
	pipeline      *pipeline.Pipeline
	importer      *scriptImporter.Importer
	ws            *workspace.Workspace
	log           *log.Logger
	modules       *module.Manifest
	prog          reload.Program
	target        uint64
	pendingReload *reload.Plan
	last          *runtime.Runtime
	errRev        uint64
	errValid      bool
	errs          int
	probRev       uint64
	probs         []context.ScriptProblem
	stats         context.ScriptStats
	fault         func(runtime.FaultReport)
	panicked      func(boundary string, v any, stack []byte)
}

func (h *scriptHost) channel() *log.ChannelLogger {
	return h.log.With(runtime.Channel)
}

func (h *scriptHost) next() reload.Program {
	g := h.ws.Committed()
	return reload.NewProgram(g.ID, g.Modules, g.Hashes)
}

func (h *scriptHost) publish(p reload.Program) error {
	if err := runtime.Publish(h.schema, p.Ordered(), h.bindings.Surface()); err != nil {
		return err
	}
	h.prog, h.target = p, p.ID
	if !h.scenario {
		h.debug.Index(p.ID, p.Ordered())
	}
	return nil
}

func (h *scriptHost) sync() error {
	if h.prog.Modules != nil && h.ws.Committed().ID == h.prog.ID {
		return nil
	}
	return h.publish(h.next())
}

func (h *scriptHost) Reload() error {
	g := h.ws.Committed()
	if h.prog.Modules != nil && (g.ID == h.prog.ID || g.ID == h.target) {
		return nil
	}
	next := h.next()
	rt := h.last
	if rt == nil || h.prog.Modules == nil {
		return h.publish(next)
	}
	plan, err := reload.Build(h.prog, next)
	if err != nil {
		return err
	}
	// Each save plans against the running VM. Only the latest plan may migrate that VM.
	queued := h.pendingReload != nil
	h.target, h.pendingReload = next.ID, plan
	if queued {
		return nil
	}
	rt.Defer(func() {
		if h.last != rt || h.pendingReload == nil {
			return
		}
		current := h.pendingReload
		h.pendingReload = nil
		for _, d := range current.Diags {
			h.channel().Warn(d.Message)
		}
		rep, err := reload.Apply(rt, h.schema, current)
		if err != nil {
			h.target = h.prog.ID
			h.channel().Error("hot reload failed, generation "+strconv.FormatUint(h.prog.ID, 10)+" keeps running",
				log.F("err", err.Error()))
			return
		}
		h.prog = current.To
		h.debug.Bind(current.To.ID, current.To.Ordered())
		h.bindProfile()
		h.channel().Info(rep.String())
	})
	return nil
}

func (h *scriptHost) Status() (uint64, bool) {
	return h.prog.ID, len(h.ws.Committed().Failed) > 0
}

func (h *scriptHost) Errors() int {
	if rev := h.pipeline.Revision(); !h.errValid || rev != h.errRev {
		h.errRev, h.errValid = rev, true
		h.errs = len(app.ScriptErrors(h.pipeline))
	}
	return h.errs
}

func (h *scriptHost) Problems() ([]context.ScriptProblem, uint64) {
	if h.importer == nil {
		return nil, 0
	}
	ps, rev := h.importer.Problems()
	if rev == h.probRev {
		return h.probs, rev
	}
	h.probRev = rev
	h.probs = h.probs[:0]
	for _, p := range ps {
		h.probs = append(h.probs, context.ScriptProblem{
			Package: p.Package, Path: p.Path, Line: p.Line, Col: p.Col,
			Code: p.Code, Error: p.Error, Message: p.Message, Help: diag.HelpText(p.Code),
		})
	}
	return h.probs, rev
}

func (h *scriptHost) Stats() (context.ScriptStats, bool) {
	if h.last == nil {
		return context.ScriptStats{}, false
	}
	s := h.last.Stats()
	types := h.stats.Types[:0]
	for _, t := range s.Types {
		types = append(types, context.ScriptTypeStats{Name: t.Name, Instances: t.Instances, Calls: t.Calls, Time: t.Time, Faults: t.Faults})
	}
	h.stats = context.ScriptStats{
		Instances: s.Instances, Update: s.Update, Fixed: s.Fixed,
		Instructions: s.Instructions, HostCalls: s.HostCalls,
		HeapObjects: s.HeapObjects, HeapBytes: s.HeapBytes,
		GCRuns: s.GCRuns, GCTime: s.GCTime,
		Faults: s.Faults, BudgetAborts: s.BudgetAborts,
		Coroutines: context.ScriptCoroutineStats{
			Active: s.Coroutines, Sleeping: s.Sleeping, ResumesPerFrame: s.Resumes, Canceled: s.CoCanceled,
		},
		Signals: context.ScriptSignalStats{
			Connections: s.Connections, EmitsPerFrame: s.Emits, HandlersPerFrame: s.Handlers,
		},
		Types: types,
	}
	return h.stats, true
}

func (h *scriptHost) Attach(w *engine.World, s *scene.Scene) (func(), error) {
	return h.AttachPrepared(w, s, nil)
}

// Resolve portal state before publishing a new VM to the code editor.
func (h *scriptHost) AttachPrepared(w *engine.World, s *scene.Scene, prepare func(*engine.World) error) (func(), error) {
	if h.scenario {
		return nil, errors.New("stop the debug scenario before Play")
	}
	if err := h.sync(); err != nil {
		return nil, err
	}
	rt := runtime.New(runtime.Options{Bindings: h.bindings, Schema: h.schema, Log: h.log, OnFault: h.fault, OnPanic: h.panicked})
	if err := rt.Link(h.prog.Ordered()); err != nil {
		return nil, err
	}
	if err := rt.Instantiate(s); err != nil {
		rt.Close()
		return nil, err
	}
	w.SetService(runtime.ServiceID, rt)
	detachMods := func() {}
	if h.modules != nil {
		d, err := h.modules.Attach(&module.AttachContext{World: w, Scene: s, Log: h.log, Editor: true, Play: true})
		if err != nil {
			w.RemoveService(runtime.ServiceID)
			rt.Close()
			return nil, err
		}
		detachMods = d
	}
	if prepare != nil {
		if err := prepare(w); err != nil {
			detachMods()
			w.RemoveService(runtime.ServiceID)
			rt.Close()
			return nil, err
		}
	}
	if h.last != nil {
		if h.debug.CanCancelStep() {
			h.channel().Info(i18n.Tr("editor.debug.scene_changed", "Script step cancelled when the scene changed"))
		}
		h.debug.CancelStep()
	}
	h.last = rt
	h.pendingReload = nil
	if h.profileMode == 2 {
		h.calls = trace.NewCalls(8192, nil)
	} else {
		h.calls = nil
	}
	h.bindProfile()
	h.startDebug()
	h.debug.Running = true
	h.debug.Bind(h.prog.ID, h.prog.Ordered())
	return func() {
		detachMods()
		rt.Machine().Profile = nil
		w.RemoveService(runtime.ServiceID)
		rt.Close()
		if h.last != rt {
			return
		}
		h.last = nil
		h.pendingReload = nil
		if h.profileMode == 2 {
			h.profileMode = 1
		}
		h.debug.Running = false
		h.target = h.prog.ID
		if err := h.sync(); err != nil {
			h.channel().Error("cannot publish script types", log.F("err", err.Error()))
		}
	}, nil
}

func (h *scriptHost) Watch(w *engine.World, node scene.NodeHandle, script, field string, lane int) (string, float64, bool, bool) {
	rt, ok := engine.ServiceOf[*runtime.Runtime](w, runtime.ServiceID)
	if !ok || rt == nil {
		return "", 0, false, false
	}
	return rt.WatchField(node, script, field, lane)
}

func (h *scriptHost) Debugger() *debugger.Session { return &h.debug }

func (h *scriptHost) DebugActive() bool {
	return h.last != nil && h.debug.Active()
}

func (h *scriptHost) ScriptStopped() bool { return h.debug.Stopped() != nil }
func (h *scriptHost) CancelDebug() {
	h.debug.Index(h.prog.ID, h.prog.Ordered())
}

func (h *scriptHost) DriveScripts(t *clock.Time, run func()) {
	h.debug.DriveAt(h.last.Machine(), t, run)
}

func (h *scriptHost) ScriptWait() time.Duration { return h.debug.WaitTime() }

func (h *scriptHost) FrameWatch(expr string) (string, error) {
	if !h.debug.Waiting() {
		return "", errors.New(i18n.Tr("editor.watch.no_frame", "No suspended script frame"))
	}
	return h.debug.Watch(h.debug.Stopped().ID, h.debug.Selected, expr)
}

// FrameOwner resolves a live node without retaining a reusable instance slot in the editor.
func (h *scriptHost) FrameOwner(stop uint64, frame int) (ids.NodeID, bool) {
	st := h.debug.Stopped()
	if !h.debug.Waiting() || h.last == nil || st.ID != stop || st.Generation != h.prog.ID || frame < 0 || frame >= len(st.Stack) {
		return ids.NodeID{}, false
	}
	return h.last.InstanceNodeID(st.Stack[frame].Owner)
}

func (h *scriptHost) startDebug() {
	h.debug.OnStepEnd = func(reason string) {
		switch reason {
		case debugger.StepOrphaned:
			reason = i18n.Tr("editor.debug.owner_gone", "Step ended because the coroutine finished or its owner was removed")
		case debugger.StepReturned:
			reason = i18n.Tr("editor.debug.returned", "Step ended when the script returned")
		}
		h.channel().Info(reason)
	}
	h.debug.OnLog = func(pos debugger.Position, text string) {
		h.channel().Info(text, log.F("file", pos.File), log.F("line", pos.Line), log.F("column", pos.Column))
	}
}

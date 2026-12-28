//go:build !aego_runtime && !aego_try && !aego_playground

package runtime

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"slices"

	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/coroutine"
	"go.akarpov.ru/aego/script/signal"
	"go.akarpov.ru/aego/script/vm"
)

const maxScriptSnapshot = 64 << 20

var errSnapshot = errors.New("invalid script runtime snapshot")

type scriptHeader struct {
	Layout                [32]byte
	Frame                 uint64
	Elapsed               float64
	Ready, Machine, Queue uint32
}

func (*Runtime) SnapshotVersion() uint16 { return 1 }

func (r *Runtime) snapshotLayout() ([32]byte, error) {
	r.dmu.Lock()
	pending := len(r.deferred)
	r.dmu.Unlock()
	if r.m == nil || r.scene == nil || r.m.Busy() || r.dirty || r.argTop != 0 || pending != 0 || len(r.spawn) != 0 || r.Pending() != 0 || len(r.evargs) != 0 || len(r.readyRun) != 0 {
		return [32]byte{}, errors.New("script snapshot requires an idle linked scene with no pending events")
	}
	h := rewind.NewHasher()
	h.String("aego.script/1")
	h.Int(len(r.inst))
	for _, in := range r.inst {
		h.Int(in.base)
		h.U32(in.node.Index)
		h.U32(in.node.Gen)
		if in.state == dead {
			continue
		}
		if !r.scene.IsAlive(in.node) {
			return [32]byte{}, errSnapshot
		}
		id := r.scene.ID(in.node)
		h.U64(id.Hi)
		h.U64(id.Lo)
		h.String(in.typ.name)
	}
	r.hashLayout(h)
	for _, list := range [][]vm.InstanceID{r.update, r.always, r.whenPaused, r.fixed} {
		hashInstances(h, list)
	}
	budget := maxScriptSnapshot - len(r.inst)
	for _, t := range r.types {
		if len(t.vals) > budget/16 {
			return [32]byte{}, errSnapshot
		}
		budget -= len(t.vals) * 16
		h.Int(len(t.vals))
	}
	return h.Sum(), nil
}

func (r *Runtime) SnapshotBytes() ([]byte, error) {
	layout, err := r.snapshotLayout()
	if err != nil {
		return nil, err
	}
	image := vm.Image{Machine: r.m, Modules: r.loaded}
	machine, err := image.SnapshotBytes()
	if err != nil {
		return nil, err
	}
	queue, err := r.co.SnapshotBytes()
	if err != nil {
		return nil, err
	}
	signals, err := r.sig.SnapshotBytes()
	if err != nil {
		return nil, err
	}
	head := scriptHeader{layout, r.frame, r.elapsed, uint32(len(r.ready)), uint32(len(machine)), uint32(len(queue))}
	le := binary.LittleEndian
	var b bytes.Buffer
	size := binary.Size(head) + len(r.inst) + 4*len(r.ready) + len(machine) + len(queue) + len(signals)
	for _, t := range r.types {
		size += len(t.vals) * 16
	}
	if size > maxScriptSnapshot {
		return nil, errSnapshot
	}
	b.Grow(size)
	if err := binary.Write(&b, le, head); err != nil {
		return nil, err
	}
	for _, in := range r.inst {
		b.WriteByte(byte(in.state))
	}
	if err := binary.Write(&b, le, r.ready); err != nil {
		return nil, err
	}
	for _, t := range r.types {
		if err := binary.Write(&b, le, t.vals); err != nil {
			return nil, err
		}
	}
	b.Write(machine)
	b.Write(queue)
	b.Write(signals)
	return b.Bytes(), nil
}

func (r *Runtime) resolveSignal(c *signal.Conn) bool {
	dst := r.live(c.Dst)
	if dst == nil || c.Method >= len(dst.typ.methods) {
		return false
	}
	c.Handler = shortName(dst.typ.methods[c.Method].Name)
	if c.Src.Kind == signal.KindScript {
		id := c.Src.Instance()
		src := r.live(id)
		if src == nil || c.Src != signal.ScriptSource(id) || c.Sig >= len(src.typ.def.Signals) {
			return false
		}
		def := src.typ.def.Signals[c.Sig]
		c.Signal, c.Sign.Params = def.Name, def.Params
	} else {
		def, ok := r.signalDef(c.Src, c.Sig)
		if !ok {
			return false
		}
		c.Signal, c.Sign.Params = def.Name, def.Params
	}
	return r.rebind(c)
}

// PrepareRestore binds script IDs only to an identical scene layout and verified bytecode.
func (r *Runtime) PrepareRestore(raw []byte) (func(), error) {
	layout, err := r.snapshotLayout()
	if err != nil {
		return nil, err
	}
	b := bytes.NewReader(raw)
	le := binary.LittleEndian
	var head scriptHeader
	if len(raw) > maxScriptSnapshot || binary.Read(b, le, &head) != nil || head.Ready > uint32(len(r.inst)) || head.Elapsed < 0 || math.IsNaN(head.Elapsed) || math.IsInf(head.Elapsed, 0) {
		return nil, errSnapshot
	}
	if layout != head.Layout {
		return nil, errors.New("script instances or node identities differ from snapshot")
	}
	states := make([]State, len(r.inst))
	if binary.Read(b, le, states) != nil {
		return nil, errSnapshot
	}
	for i, state := range states {
		if state > dead || (state == dead) != (r.inst[i].state == dead) {
			return nil, errSnapshot
		}
	}
	ready := make([]vm.InstanceID, head.Ready)
	if binary.Read(b, le, ready) != nil {
		return nil, errSnapshot
	}
	seen := make(map[vm.InstanceID]bool, len(ready))
	for _, id := range ready {
		in := r.live(id)
		if in == nil || in.typ.ready == nil || seen[id] {
			return nil, errSnapshot
		}
		seen[id] = true
	}
	values := make(map[*scriptType][]vm.Value, len(r.types))
	for _, t := range r.types {
		if len(t.vals) > b.Len()/16 {
			return nil, errSnapshot
		}
		slots := make([]vm.Value, len(t.vals))
		if binary.Read(b, le, slots) != nil {
			return nil, errSnapshot
		}
		values[t] = slots
	}
	for _, in := range r.inst {
		if in.state != dead && values[in.typ][in.base] != bind.NodeValue(in.node) {
			return nil, errSnapshot
		}
	}
	if uint64(head.Machine)+uint64(head.Queue) > uint64(b.Len()) {
		return nil, errSnapshot
	}
	body := raw[len(raw)-b.Len():]
	image := vm.Image{Machine: r.m, Modules: r.loaded}
	m, err := image.PrepareMachine(body[:head.Machine])
	if err != nil {
		return nil, err
	}
	if !m.CheckOwners(func(id vm.InstanceID, f *vm.Func) bool {
		in := r.live(id)
		return in != nil && slices.Contains(in.typ.methods, f)
	}) {
		return nil, errors.New("invalid suspended script owner")
	}
	body = body[head.Machine:]
	queue, err := coroutine.PrepareState(m, body[:head.Queue])
	if err != nil {
		return nil, err
	}
	signals, err := signal.RestoreRegistry(body[head.Queue:], r.resolveSignal)
	if err != nil {
		return nil, err
	}
	return func() {
		image.Install(m)
		r.co.Restore(queue)
		r.sig = signals
		r.frame, r.elapsed, r.ready = head.Frame, head.Elapsed, ready
		for i, state := range states {
			r.inst[i].state = state
		}
		for _, t := range r.types {
			t.vals = values[t]
		}
	}, nil
}

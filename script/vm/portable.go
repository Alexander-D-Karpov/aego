package vm

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"

	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/script/bytecode"
)

const (
	maxSnapshotSize  = 64 << 20
	maxSlots         = 1 << 18
	maxContinuations = 1 << 16
)

var errSnapshot = errors.New("invalid VM snapshot")

// Image resolves persisted function indices against the same ordered, verified modules.
type Image struct {
	Machine *Machine
	Modules []*Module
}

func (Image) SnapshotVersion() uint16 { return 1 }

func (v Image) program() ([32]byte, []*Func, error) {
	m := v.Machine
	if m == nil || m.Busy() {
		return [32]byte{}, nil, errors.New("cannot snapshot an executing machine")
	}
	h := rewind.NewHasher()
	h.String("aego.vm/1")
	h.Int(m.opt.GCThreshold)
	h.Int(m.opt.MaxCallDepth)
	h.U64(m.opt.Budget)
	h.Int(m.opt.MaxHeap)
	h.Int(len(m.statics))
	for _, s := range m.statics {
		h.String(s)
	}
	h.Int(len(v.Modules))
	var functions []*Func
	for _, mod := range v.Modules {
		if mod == nil || mod.src == nil {
			return [32]byte{}, nil, errSnapshot
		}
		h.Bytes(bytecode.Encode(mod.src))
		functions = append(functions, mod.Funcs...)
	}
	return h.Sum(), functions, nil
}

type imageWriter struct{ data []byte }

func (w *imageWriter) u(n uint32) { w.data = binary.LittleEndian.AppendUint32(w.data, n) }
func (w *imageWriter) values(vs []Value) {
	for _, v := range vs {
		w.data = binary.LittleEndian.AppendUint64(w.data, v.A)
		w.data = binary.LittleEndian.AppendUint64(w.data, v.B)
	}
}
func (w *imageWriter) indices(list []uint32) {
	w.u(uint32(len(list)))
	for _, n := range list {
		w.u(n)
	}
}

func (v Image) SnapshotBytes() ([]byte, error) {
	key, functions, err := v.program()
	if err != nil {
		return nil, err
	}
	m := v.Machine
	h := &m.heap
	if len(h.objs) > maxSlots || len(m.cos) > maxContinuations || h.bytes > maxSnapshotSize || h.since > maxSnapshotSize {
		return nil, errors.New("VM snapshot exceeds memory budget")
	}
	ids := make(map[*Func]uint32, len(functions))
	for i, f := range functions {
		ids[f] = uint32(i)
	}
	w := imageWriter{data: key[:]}
	w.u(uint32(h.since))
	w.u(uint32(m.hostNext))
	w.values(m.hostStrings[:])
	w.u(uint32(len(h.objs)))
	for i := range h.objs {
		o := &h.objs[i]
		w.u(o.gen)
		switch {
		case !o.live:
			w.u(0)
		case o.str:
			w.u(1)
			w.u(uint32(len(o.s)))
			w.data = append(w.data, o.s...)
		default:
			if o.width < 1 || o.width > 32 || o.mask>>o.width != 0 || o.size != 48+cap(o.elems)*16 {
				return nil, errSnapshot
			}
			w.u(2)
			w.u(uint32(o.width))
			w.u(o.mask)
			w.u(uint32(len(o.elems)))
			w.u(uint32(cap(o.elems)))
			w.values(o.elems)
		}
	}
	w.indices(h.free)
	w.u(uint32(len(m.cos)))
	for i := range m.cos {
		c := &m.cos[i]
		w.u(c.gen)
		if !c.live {
			w.u(0)
			continue
		}
		id, ok := ids[c.fn]
		if !ok || c.state != CoSuspended || c.canceled || !resumePoint(c.fn, c.pc) {
			return nil, fmt.Errorf("cannot save coroutine %d at this program counter", i)
		}
		w.u(1 + id)
		w.u(uint32(c.pc))
		w.u(uint32(c.owner))
		w.values(c.regs)
		if len(w.data) > maxSnapshotSize {
			return nil, errSnapshot
		}
	}
	w.indices(m.cofree)
	if len(w.data) > maxSnapshotSize {
		return nil, errSnapshot
	}
	return w.data, nil
}

func resumePoint(f *Func, pc int) bool {
	return f.Coroutine && pc > 0 && pc < len(f.code) && f.code[pc-1].Op() == bytecode.YIELD
}

type imageReader struct {
	data []byte
	bad  bool
}

func (r *imageReader) u() uint32 {
	if len(r.data) < 4 {
		r.bad = true
		return 0
	}
	v := binary.LittleEndian.Uint32(r.data)
	r.data = r.data[4:]
	return v
}
func (r *imageReader) values(dst []Value) bool {
	if len(dst) > len(r.data)/16 {
		return false
	}
	for i := range dst {
		dst[i].A = binary.LittleEndian.Uint64(r.data)
		dst[i].B = binary.LittleEndian.Uint64(r.data[8:])
		r.data = r.data[16:]
	}
	return true
}
func (r *imageReader) free(slots, live int, occupied func(int) bool) []uint32 {
	n := r.u()
	if int(n) != slots-live || int(n) > len(r.data)/4 {
		r.bad = true
		return nil
	}
	seen := make([]bool, slots)
	list := make([]uint32, n)
	for i := range list {
		id := r.u()
		if id >= uint32(slots) || seen[id] || occupied(int(id)) {
			r.bad = true
			return nil
		}
		list[i] = id
		seen[id] = true
	}
	return list
}

// Slots are decoded once in handle order. Values retain their generation, including aliases and cycles.
func (v Image) PrepareRestore(data []byte) (func(), error) {
	next, err := v.PrepareMachine(data)
	if err != nil {
		return nil, err
	}
	return func() { v.Install(next) }, nil
}

// Install transfers the decoded data without changing the host binding table.
func (v Image) Install(next *Machine) {
	m := v.Machine
	m.heap = next.heap
	m.marker = Marker{}
	m.hostStrings, m.hostNext = next.hostStrings, next.hostNext
	m.cos, m.cofree, m.colive = next.cos, next.cofree, next.colive
}

// PrepareMachine leaves the source untouched so the scheduler can verify all suspended frames.
func (v Image) PrepareMachine(data []byte) (*Machine, error) {
	key, functions, err := v.program()
	if err != nil {
		return nil, err
	}
	if len(data) > maxSnapshotSize || !bytes.HasPrefix(data, key[:]) {
		return nil, errors.New("invalid VM image size or program mismatch")
	}
	r := imageReader{data: data[len(key):]}
	m := v.Machine
	h := Heap{limit: m.heap.limit, since: int(r.u())}
	pos := r.u()
	var cache [hostStringCacheSize]Value
	if h.since < 0 || h.since > maxSnapshotSize || pos >= hostStringCacheSize || !r.values(cache[:]) {
		return nil, errSnapshot
	}
	n := r.u()
	if n > maxSlots || int(n) > len(r.data)/8 {
		return nil, errSnapshot
	}
	h.objs = make([]object, n)
	for i := range h.objs {
		o := &h.objs[i]
		o.gen = r.u()
		if o.gen == 0 {
			return nil, errSnapshot
		}
		switch r.u() {
		case 0:
			continue
		case 1:
			size := r.u()
			if size == 0 || size > uint32(len(r.data)) {
				return nil, errSnapshot
			}
			o.str, o.s, o.size = true, string(r.data[:size]), int(size)+32
			r.data = r.data[size:]
		case 2:
			o.width, o.mask = int(r.u()), r.u()
			count, capacity := r.u(), r.u()
			if o.width < 1 || o.width > 32 || o.mask>>o.width != 0 || count > capacity || int(count%uint32(o.width)) != 0 || capacity > uint32((maxSnapshotSize-h.bytes)/16) || count > uint32(len(r.data)/16) {
				return nil, errSnapshot
			}
			o.size = 48 + int(capacity)*16
			o.elems = make([]Value, count, capacity)
			if !r.values(o.elems) {
				return nil, errSnapshot
			}
			h.sliceCount++
		default:
			return nil, errSnapshot
		}
		o.live = true
		h.live++
		h.bytes += o.size
		if h.bytes > maxSnapshotSize || h.limit > 0 && h.bytes > h.limit {
			return nil, errSnapshot
		}
	}
	h.free = r.free(len(h.objs), h.live, func(i int) bool { return h.objs[i].live })
	n = r.u()
	if r.bad || n > maxContinuations || int(n) > len(r.data)/8 {
		return nil, errSnapshot
	}
	cos := make([]coroutine, n)
	live := 0
	for i := range cos {
		c := &cos[i]
		c.gen = r.u()
		if c.gen == 0 {
			return nil, errSnapshot
		}
		index := r.u()
		if index == 0 {
			continue
		}
		if index > uint32(len(functions)) {
			return nil, errSnapshot
		}
		c.fn = functions[index-1]
		c.pc = int(r.u())
		c.owner = InstanceID(r.u())
		if !resumePoint(c.fn, c.pc) {
			return nil, errSnapshot
		}
		c.regs = make([]Value, c.fn.Regs)
		if !r.values(c.regs) {
			return nil, errSnapshot
		}
		c.live, c.state = true, CoSuspended
		live++
	}
	free := r.free(len(cos), live, func(i int) bool { return cos[i].live })
	if r.bad || len(r.data) != 0 {
		return nil, errSnapshot
	}
	next := &Machine{opt: m.opt, heap: h, hostStrings: cache, hostNext: uint8(pos), cos: cos, cofree: free, colive: live}
	return next, nil
}

// CheckOwners verifies the target of every continuation before resuming it.
func (m *Machine) CheckOwners(valid func(InstanceID, *Func) bool) bool {
	for i := range m.cos {
		c := &m.cos[i]
		if c.live && !valid(c.owner, c.fn) {
			return false
		}
	}
	return true
}

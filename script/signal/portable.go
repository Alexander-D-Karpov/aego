package signal

import (
	"encoding/binary"
	"errors"

	"go.akarpov.ru/aego/script/vm"
)

const maxSnapshotConnections = 65536

var errSnapshot = errors.New("invalid signal registry snapshot")

// Each connection records its position within the source, independent of map order and slot reuse.
func (r *Registry) SnapshotBytes() ([]byte, error) {
	if r.depth != 0 || r.pending || len(r.conns) > maxSnapshotConnections {
		return nil, errSnapshot
	}
	order := make([]uint32, len(r.conns))
	for _, list := range r.bySrc {
		for j, i := range list {
			order[i] = uint32(j + 1)
		}
	}
	le := binary.LittleEndian
	b := le.AppendUint32(nil, uint32(len(r.conns)))
	for i, e := range r.conns {
		b = le.AppendUint32(b, e.gen)
		b = le.AppendUint32(b, order[i])
		if !e.live {
			continue
		}
		c := e.c
		if c.Go != nil || c.Src.Kind == KindHandle {
			return nil, errors.New("cannot serialize a Go callback or external signal handle")
		}
		b = append(b, c.Src.Kind)
		b = le.AppendUint64(b, c.Src.A)
		b = le.AppendUint64(b, c.Src.B)
		b = le.AppendUint32(b, uint32(c.Sig))
		b = le.AppendUint32(b, uint32(c.Dst))
		b = le.AppendUint32(b, uint32(c.Method))
	}
	for _, i := range r.free {
		b = le.AppendUint32(b, i)
	}
	return b, nil
}

// RestoreRegistry resolves names and signatures against the linked program without executing scripts.
func RestoreRegistry(b []byte, resolve func(*Conn) bool) (*Registry, error) {
	le := binary.LittleEndian
	if len(b) < 4 || resolve == nil {
		return nil, errSnapshot
	}
	n := le.Uint32(b)
	b = b[4:]
	if n > maxSnapshotConnections || int(n) > len(b)/8 {
		return nil, errSnapshot
	}
	r := New()
	r.conns = make([]entry, n)
	order := make([]uint32, n)
	for i := range r.conns {
		if len(b) < 8 {
			return nil, errSnapshot
		}
		e := &r.conns[i]
		e.gen, order[i] = le.Uint32(b), le.Uint32(b[4:])
		if e.gen == 0 {
			return nil, errSnapshot
		}
		b = b[8:]
		if order[i] == 0 {
			continue
		}
		if len(b) < 29 || b[0] > KindComponent {
			return nil, errSnapshot
		}
		c := &e.c
		c.Src = Source{Kind: b[0], A: le.Uint64(b[1:]), B: le.Uint64(b[9:])}
		c.Sig, c.Dst, c.Method = int(le.Uint32(b[17:])), vm.InstanceID(le.Uint32(b[21:])), int(le.Uint32(b[25:]))
		b = b[29:]
		if c.Sig < 0 || c.Method < 0 || !resolve(c) {
			return nil, errSnapshot
		}
		r.bySrc[c.Src] = append(r.bySrc[c.Src], 0)
		r.n++
		if c.Src.Kind != KindScript {
			r.hosted++
		}
		e.live = true
	}
	if len(b) != 4*(len(r.conns)-r.n) {
		return nil, errSnapshot
	}
	for len(b) != 0 {
		i := le.Uint32(b)
		if i >= n || order[i] != 0 {
			return nil, errSnapshot
		}
		order[i] = 1
		r.free = append(r.free, i)
		b = b[4:]
	}
	for i, e := range r.conns {
		if !e.live {
			continue
		}
		list := r.bySrc[e.c.Src]
		j := order[i] - 1
		if j >= uint32(len(list)) || list[j] != 0 {
			return nil, errSnapshot
		}
		list[j] = uint32(i + 1)
	}
	for _, list := range r.bySrc {
		for i := range list {
			list[i]--
		}
	}
	return r, nil
}

package coroutine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"

	"go.akarpov.ru/aego/script/vm"
)

const maxWaits = 65536

var errQueue = errors.New("invalid suspended coroutine queue")

type queueHeader struct {
	Seq, Frame, UFrame, Fixed uint64
	Now, Real                 float64
	Count, Woken, Completed   uint32
}

type queueRecord struct {
	Gen         uint32
	Live, Where uint8
	Owner       uint32
	Seq         uint64
	Pos         uint32
	Key         float64
	Frame       uint64
	Target      vm.CoHandle
	Order       uint32
}

type queuedItem struct {
	Handle vm.CoHandle
	Seq    uint64
}

func (s *Scheduler) SnapshotBytes() ([]byte, error) {
	if s.inFrame || s.inU || s.inFixed || s.m.Busy() {
		return nil, errors.New("cannot snapshot running coroutines")
	}
	if len(s.recs) > maxWaits || len(s.woken)+len(s.hwoken) > maxWaits {
		return nil, errQueue
	}
	if len(s.handles) != 0 {
		return nil, errors.New("external await requires a registered snapshot codec")
	}
	var buf bytes.Buffer
	le := binary.LittleEndian
	head := queueHeader{s.seq, s.frame, s.uframe, s.fixedN, s.now, s.real, uint32(len(s.recs)), uint32(len(s.woken)), uint32(len(s.hwoken))}
	if err := binary.Write(&buf, le, head); err != nil {
		return nil, err
	}
	order := make([]uint32, len(s.recs))
	for _, list := range s.awaiting {
		for i, id := range list {
			order[id] = uint32(i)
		}
	}
	for i, r := range s.recs {
		next := queueRecord{Gen: r.gen}
		if r.live {
			next = queueRecord{r.gen, 1, r.where, uint32(r.owner), r.seq, uint32(r.pos), r.key, r.frame, r.target, order[i]}
		}
		if err := binary.Write(&buf, le, next); err != nil {
			return nil, err
		}
	}
	for _, list := range [][]item{s.woken, s.hwoken} {
		for _, v := range list {
			if err := binary.Write(&buf, le, queuedItem{v.h, v.seq}); err != nil {
				return nil, err
			}
		}
	}
	return buf.Bytes(), nil
}

func validSeconds(v float64) bool { return v >= 0 && !math.IsInf(v, 0) }

// PrepareState checks each handle against the staged machine before either owner is installed.
func PrepareState(m *vm.Machine, raw []byte) (*State, error) {
	r := bytes.NewReader(raw)
	le := binary.LittleEndian
	var head queueHeader
	if binary.Read(r, le, &head) != nil || head.Count > maxWaits || uint64(head.Woken)+uint64(head.Completed) > maxWaits || !validSeconds(head.Now) || !validSeconds(head.Real) {
		return nil, errQueue
	}
	if int(head.Count)*binary.Size(queueRecord{})+int(head.Woken+head.Completed)*binary.Size(queuedItem{}) != r.Len() {
		return nil, errQueue
	}
	tmp := &Scheduler{seq: head.Seq, frame: head.Frame, uframe: head.UFrame, fixedN: head.Fixed, now: head.Now, real: head.Real, awaiting: make(map[vm.CoHandle][]uint32)}
	tmp.recs = make([]rec, head.Count)
	queues := map[uint8]*queue{inFrames: &tmp.frames, inTimed: &tmp.timed, inFixed: &tmp.fixed, inUnscaled: &tmp.unscaled}
	order := make([]uint32, len(tmp.recs))
	seen := make(map[uint64]bool)
	for i := range tmp.recs {
		var entry queueRecord
		if binary.Read(r, le, &entry) != nil {
			return nil, errQueue
		}
		cur := &tmp.recs[i]
		cur.gen = entry.Gen
		if entry.Live == 0 {
			if entry != (queueRecord{Gen: entry.Gen}) {
				return nil, errQueue
			}
			continue
		}
		h := vm.CoHandle{Index: uint32(i), Gen: entry.Gen}
		owner, ok := m.CoOwner(h)
		if !ok || uint32(owner) != entry.Owner || entry.Live != 1 || entry.Seq == 0 || entry.Seq > head.Seq || seen[entry.Seq] || entry.Pos >= maxWaits || !validSeconds(entry.Key) {
			return nil, errQueue
		}
		seen[entry.Seq] = true
		tmp.live++
		*cur = rec{gen: h.Gen, live: true, owner: owner, seq: entry.Seq, where: entry.Where, pos: int(entry.Pos), key: entry.Key, frame: entry.Frame, target: entry.Target}
		order[i] = entry.Order
		if cur.where == inAwait {
			if cur.target == h || !m.CoRunning(vm.CoValue(cur.target)) {
				return nil, errQueue
			}
			tmp.awaiting[cur.target] = append(tmp.awaiting[cur.target], 0)
			tmp.waiters++
		} else if cur.where != inNone {
			q := queues[cur.where]
			if q == nil || !cur.target.IsZero() || entry.Order != 0 {
				return nil, errQueue
			}
			q.heap = append(q.heap, 0)
		}
	}
	if tmp.live != m.Stats().Coroutines {
		return nil, errQueue
	}
	for i, cur := range tmp.recs {
		if !cur.live || cur.where == inNone {
			continue
		}
		var list []uint32
		pos := cur.pos
		if cur.where == inAwait {
			list = tmp.awaiting[cur.target]
			pos = int(order[i])
		} else {
			list = queues[cur.where].heap
		}
		if uint(pos) >= uint(len(list)) || list[pos] != 0 {
			return nil, errQueue
		}
		list[pos] = uint32(i + 1)
	}
	for _, q := range queues {
		for i := range q.heap {
			q.heap[i]--
			if i != 0 && tmp.less(q.heap[i], q.heap[(i-1)/2]) {
				return nil, errQueue
			}
		}
	}
	for _, list := range tmp.awaiting {
		for i := range list {
			list[i]--
		}
	}
	ready := make(map[vm.CoHandle]bool)
	for k, n := range []uint32{head.Woken, head.Completed} {
		list := make([]item, n)
		for i := range list {
			var x queuedItem
			if binary.Read(r, le, &x) != nil || x.Handle.Index >= head.Count || x.Handle.Gen == 0 || x.Seq > head.Seq || ready[x.Handle] {
				return nil, errQueue
			}
			if a := tmp.get(x.Handle); a != nil && (a.where != inNone || a.seq != x.Seq) {
				return nil, errQueue
			}
			ready[x.Handle] = true
			list[i] = item{x.Handle, x.Seq}
		}
		if k == 0 {
			tmp.woken = list
		} else {
			tmp.hwoken = list
		}
	}
	for i, cur := range tmp.recs {
		if cur.live && cur.where == inNone && !ready[vm.CoHandle{Index: uint32(i), Gen: cur.gen}] {
			return nil, errQueue
		}
	}
	var state State
	tmp.Capture(&state)
	return &state, nil
}

package coroutine_test

import (
	"bytes"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/script/coroutine"
	"go.akarpov.ru/aego/script/vm"
)

func TestPortableScheduler(t *testing.T) {
	a, b := newRig(t), newRig(t)
	for i, name := range []string{"S.Next", "S.Fixed", "S.Frames", "S.Wait", "S.Await", "S.Wait", "S.Fixed"} {
		a.spawn(t, name, i+1)
	}
	a.s.Frame(.125)
	a.s.Fixed()
	b.selfs = a.selfs
	state, err := (vm.Image{Machine: a.m, Modules: []*vm.Module{a.lm}}).SnapshotBytes()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := a.s.SnapshotBytes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coroutine.PrepareState(b.m, raw); err == nil {
		t.Fatal("orphaned scheduler")
	}
	image := vm.Image{Machine: b.m, Modules: []*vm.Module{b.lm}}
	next, err := image.PrepareMachine(state)
	if err != nil {
		t.Fatal(err)
	}
	for cut := range len(raw) {
		if _, err := coroutine.PrepareState(next, raw[:cut]); err == nil {
			t.Fatal(cut)
		}
	}
	queues, err := coroutine.PrepareState(next, raw)
	if err != nil {
		t.Fatal(err)
	}
	image.Install(next)
	b.s.Restore(queues)
	hash := func(r *rig) [32]byte { h := rewind.NewHasher(); r.s.Hash(h); r.m.Hash(h); return h.Sum() }
	again, err := b.s.SnapshotBytes()
	if err != nil || !bytes.Equal(raw, again) || hash(a) != hash(b) {
		t.Fatal("not canonical", err)
	}
	a.hits = nil
	for i := range 10 {
		for _, r := range []*rig{a, b} {
			r.s.Fixed()
			r.s.Frame(.125)
		}
		if !slices.Equal(a.hits, b.hits) || hash(a) != hash(b) {
			t.Fatal(i, a.hits, b.hits)
		}
	}
	if len(a.hits) == 0 {
		t.Fatal("no resumptions")
	}
}

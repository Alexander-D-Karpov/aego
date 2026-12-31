package scene

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/strs"
	"go.akarpov.ru/aego/engine/schema"
)

func tagScene(t testing.TB) *Scene {
	t.Helper()
	types := NewTypes(schema.NewRegistry())
	if err := RegisterComponent[Tags](types, schema.Name(TagsName)); err != nil {
		t.Fatal(err)
	}
	if err := types.Schema().Freeze(); err != nil {
		t.Fatal(err)
	}
	return New(types, nil, Options{})
}

func TestTagIndexAndPrefixes(t *testing.T) {
	s := tagScene(t)
	a := s.Create(s.Root(), "a")
	b := s.Create(s.Root(), "b")
	s.AddTag(a, "Enemy.Flying")
	s.AddTag(a, "Enemy.Boss")
	s.AddTag(b, "Enemy")
	s.Flush()
	s.UpdateTransforms()
	out := make([]NodeHandle, 8)
	if n := s.WithTag("Enemy", out); n != 2 || out[0] != a || out[1] != b {
		t.Fatalf("Enemy: %d %v", n, out[:n])
	}
	if n := s.WithTag("Enemy.Flying", out); n != 1 || out[0] != a {
		t.Fatal("full tag")
	}
	if !s.HasTag(a, "Enemy") || s.HasTag(b, "Enemy.Flying") || s.AddTag(a, "bad..tag") {
		t.Fatal("HasTag or validation")
	}
	s.RemoveTag(a, "Enemy.Flying")
	if n := s.WithTag("Enemy.Flying", out); n != 0 || !s.HasTag(a, "Enemy") {
		t.Fatal("removing one tag must keep the shared prefix")
	}
	s.SetEnabled(b, false)
	s.UpdateTransforms()
	if n := s.WithTag("Enemy", out); n != 1 || s.WithTagAll("Enemy", out) != 2 {
		t.Fatal("disabled nodes")
	}
	s.Destroy(a)
	if n := s.WithTagAll("Enemy", out); n != 1 || out[0] != b {
		t.Fatal("a destroyed node must leave the index")
	}
}

func TestTagsLoadedThroughSchemaWrites(t *testing.T) {
	s := tagScene(t)
	h := s.Create(s.Root(), "n")
	p, _ := s.AddByType(h, schema.HashName(TagsName))
	(*Tags)(p).Tags = []string{"Pickup"}
	s.TagsChanged(h)
	s.Flush()
	s.UpdateTransforms()
	out := make([]NodeHandle, 1)
	if s.WithTag("Pickup", out) != 1 {
		t.Fatal("a tag written directly and announced with TagsChanged is not indexed")
	}
}

func TestTagQueryAllocatesNothing(t *testing.T) {
	s := tagScene(t)
	for i := range 10000 {
		h := s.Create(s.Root(), "n")
		if i%3 == 0 {
			s.AddTag(h, "Group.A")
		}
	}
	s.Flush()
	s.UpdateTransforms()
	out := make([]NodeHandle, 4096)
	s.WithTag("Group", out)
	if n := testing.AllocsPerRun(50, func() { s.WithTag("Group", out) }); n != 0 {
		t.Fatalf("WithTag allocates %v", n)
	}
}

// expectedLists removes and appends one node at a time, in the order the nodes changed.
func expectedLists(s *Scene, x *tagIndex) map[strs.StringID][]NodeHandle {
	lists := map[strs.StringID][]NodeHandle{}
	for id, l := range x.lists {
		lists[id] = slices.Clone(l)
	}
	for _, h := range x.dirty {
		var next []strs.StringID
		if t, ok := Get[Tags](s, h); ok && s.IsAlive(h) {
			for _, tag := range t.Tags {
				for i := range len(tag) + 1 {
					if i == len(tag) || tag[i] == '.' {
						if id := s.interner.Intern(tag[:i]); !slices.Contains(next, id) {
							next = append(next, id)
						}
					}
				}
			}
		}
		for _, id := range x.byNode[h] {
			if !slices.Contains(next, id) {
				lists[id] = slices.DeleteFunc(lists[id], func(n NodeHandle) bool { return n == h })
			}
		}
		for _, id := range next {
			if !slices.Contains(x.byNode[h], id) {
				lists[id] = append(lists[id], h)
			}
		}
	}
	return lists
}

func TestTagListsKeepTheirOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 4))
	s := tagScene(t)
	x := s.tagIdx()
	tags := []string{"Enemy", "Enemy.Flying", "Enemy.Ground.Tank", "Pickup", "Player"}
	var live []NodeHandle
	largest := 0
	for round := range 1500 {
		for range r.IntN(60) {
			switch op := r.IntN(6); {
			case op < 2 || len(live) == 0:
				h := s.Create(s.Root(), "n")
				live = append(live, h)
				s.AddTag(h, tags[r.IntN(len(tags))])
			case op == 2:
				i := r.IntN(len(live))
				s.Destroy(live[i])
				live = slices.Delete(live, i, i+1)
			case op == 3:
				s.AddTag(live[r.IntN(len(live))], tags[r.IntN(len(tags))])
			default:
				s.RemoveTag(live[r.IntN(len(live))], tags[r.IntN(len(tags))])
			}
		}
		if r.IntN(25) == 0 {
			for _, h := range live {
				s.Destroy(h)
			}
			live = live[:0]
		}
		s.Flush()
		want := expectedLists(s, x)
		before := len(x.byNode)
		x.refresh(s)
		largest = max(largest, before-len(x.byNode))
		if !maps.EqualFunc(x.lists, want, slices.Equal[[]NodeHandle]) {
			t.Fatalf("round %d: lists %v, want %v", round, x.lists, want)
		}
	}
	if largest < 50 {
		t.Fatalf("at most %d nodes lost their tags at once", largest)
	}
}

func BenchmarkDestroyTagged2000(b *testing.B) {
	for b.Loop() {
		b.StopTimer()
		s := tagScene(b)
		nodes := make([]NodeHandle, 2000)
		for i := range nodes {
			nodes[i] = s.Create(s.Root(), "n")
			s.AddTag(nodes[i], "Enemy.Ground")
		}
		s.Flush()
		s.HasTag(nodes[0], "Enemy")
		b.StartTimer()
		for _, h := range slices.Backward(nodes) {
			s.Destroy(h)
		}
		s.Flush()
		s.HasTag(nodes[0], "Enemy")
	}
}

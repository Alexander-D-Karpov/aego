package scene

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// lowestFreeName tries every number from the start, the rule names follow.
func lowestFreeName(s *Scene, parent NodeHandle, name string, self NodeHandle) string {
	free := func(name string) bool {
		h := s.Child(parent, name)
		return h.IsZero() || h == self
	}
	if free(name) {
		return name
	}
	base := name
	if i := strings.LastIndexByte(name, '_'); i > 0 {
		if _, err := strconv.Atoi(name[i+1:]); err == nil {
			base = name[:i]
		}
	}
	n := 2
	for !free(base + "_" + strconv.Itoa(n)) {
		n++
	}
	return base + "_" + strconv.Itoa(n)
}

func TestUniqueNamesTakeTheLowestFreeNumber(t *testing.T) {
	names := []string{"Bullet", "Bullet_2", "Bullet_7", "Bullet_03", "Enemy", "Enemy_x", "Enemy_x_4", "_1", "a_-3", "a", "a_12345678901234567890"}
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 1))
		s := New(newTypes(t), nil, Options{})
		parents := []NodeHandle{s.Root(), s.Create(s.Root(), "A"), s.Create(s.Root(), "B")}
		var live []NodeHandle
		for step := range 1200 {
			parent, name := parents[r.IntN(len(parents))], names[r.IntN(len(names))]
			switch k := r.IntN(12); {
			case k < 6 || len(live) == 0:
				want := lowestFreeName(s, parent, name, NodeHandle{})
				h := s.Create(parent, name)
				if got := s.Name(h); got != want {
					t.Fatalf("seed %d step %d: created %q as %q, want %q", seed, step, name, got, want)
				}
				live = append(live, h)
			case k < 8:
				i := r.IntN(len(live))
				s.Destroy(live[i])
				live = append(live[:i], live[i+1:]...)
			case k < 9:
				if err := s.Reparent(live[r.IntN(len(live))], parent, -1); err != nil {
					t.Fatal(err)
				}
			case k < 10:
				h := live[r.IntN(len(live))]
				want := lowestFreeName(s, s.Parent(h), name, h)
				if got := s.SetName(h, name); got != want {
					t.Fatalf("seed %d step %d: renamed to %q as %q, want %q", seed, step, name, got, want)
				}
			case k < 11:
				s.Flush()
			default:
				s.Flush()
				s.Restore(s.Capture(nil))
			}
		}
		for _, h := range live {
			s.Destroy(h)
		}
		s.Flush()
		if len(s.freeSuffix) != 0 {
			t.Fatalf("seed %d: numbers remembered for destroyed nodes: %v", seed, s.freeSuffix)
		}
	}
}

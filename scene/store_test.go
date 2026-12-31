package scene

import (
	"math/rand/v2"
	"slices"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
)

// storeModel keeps the storage rules with plain searches: removals swap in the last entry in the order they were asked for, then added components follow.
type storeModel struct {
	nodes, dead, pending []NodeHandle
}

func (m *storeModel) has(h NodeHandle) bool {
	return slices.Contains(m.pending, h) || slices.Contains(m.nodes, h) && !slices.Contains(m.dead, h)
}

func (m *storeModel) add(h NodeHandle) {
	if i := slices.Index(m.dead, h); i >= 0 {
		m.dead = slices.Delete(m.dead, i, i+1)
	} else if !m.has(h) {
		m.pending = append(m.pending, h)
	}
}

func (m *storeModel) remove(h NodeHandle) {
	if i := slices.Index(m.pending, h); i >= 0 {
		m.pending = slices.Delete(m.pending, i, i+1)
	} else if m.has(h) {
		m.dead = append(m.dead, h)
	}
}

func (m *storeModel) drop(h NodeHandle) {
	if i, last := slices.Index(m.nodes, h), len(m.nodes)-1; i >= 0 {
		m.nodes[i] = m.nodes[last]
		m.nodes = m.nodes[:last]
	}
}

func (m *storeModel) flush(destroyed []NodeHandle) {
	for _, h := range m.dead {
		m.drop(h)
	}
	for _, h := range m.pending {
		if !slices.Contains(destroyed, h) {
			m.nodes = append(m.nodes, h)
		}
	}
	for _, h := range destroyed {
		m.drop(h)
	}
	m.dead, m.pending = nil, nil
}

func TestStoreKeepsDenseOrder(t *testing.T) {
	for seed := range uint64(80) {
		r := rand.New(rand.NewPCG(seed, 3))
		s := New(newTypes(t), nil, Options{})
		st := Store[Velocity](s)
		var m storeModel
		var live, destroyed []NodeHandle
		var key rewind.Key
		var saved storeModel
		var savedLive []NodeHandle
		value := func(h NodeHandle) mathx.Vec2 { return mathx.Vec2{X: float32(h.Index), Y: float32(h.Gen)} }
		for step := range 800 {
			k := r.IntN(20)
			if k < 4 || len(live) == 0 {
				live = append(live, s.Create(s.Root(), "n"))
				continue
			}
			i := r.IntN(len(live))
			h := live[i]
			switch {
			case k < 10:
				if v := Add[Velocity](s, h); v != nil {
					v.Value = value(h)
				}
				m.add(h)
			case k < 15:
				Remove[Velocity](s, h)
				m.remove(h)
			case k < 16:
				s.Destroy(h)
				live = slices.Delete(live, i, i+1)
				destroyed = append(destroyed, h)
			case k < 18:
				s.Flush()
				m.flush(destroyed)
				destroyed = nil
			case k < 19:
				s.Flush()
				m.flush(destroyed)
				destroyed = nil
				key, savedLive = s.Capture(nil), slices.Clone(live)
				saved = storeModel{nodes: slices.Clone(m.nodes)}
			case key != nil:
				s.Restore(key)
				live, destroyed = slices.Clone(savedLive), nil
				m = storeModel{nodes: slices.Clone(saved.nodes)}
			}
			if !slices.Equal(st.Nodes(), m.nodes) {
				t.Fatalf("seed %d step %d: dense order %v, want %v", seed, step, st.Nodes(), m.nodes)
			}
			for _, h := range live {
				v, ok := Get[Velocity](s, h)
				if ok != m.has(h) || ok && v.Value != value(h) {
					t.Fatalf("seed %d step %d: component of %v = %v, %v", seed, step, h, v, ok)
				}
			}
		}
	}
}

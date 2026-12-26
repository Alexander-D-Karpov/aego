package tiles

import (
	"go.akarpov.ru/aego/modules/navigation/mesh"

	"fmt"
	"math"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/core/rewind"
	"go.akarpov.ru/aego/scene"
)

type meshProfileKey struct {
	group  ids.NodeID
	radius float32
}

type authoredMesh struct {
	err      error
	revision uint64
	mesh     *NavMesh2D
	hash     [32]byte
	seen     uint64
}

func (m *LevelManager) agentNavigation(h scene.NodeHandle, radius float32) Navigator2D {
	sc := m.scene
	group := sc.Parent(h)
	if group.IsZero() || !sc.HasTag(group, "NavMesh") {
		if g := m.grids[m.regionOf(h)]; g != nil {
			return g
		}
		return nil
	}
	if !(radius >= 0) || math.IsInf(float64(radius), 0) {
		return nil
	}
	key := meshProfileKey{sc.ID(group), radius}
	cache := m.meshes[key]
	if cache == nil {
		if m.meshes == nil {
			m.meshes = make(map[meshProfileKey]*authoredMesh)
		}
		cache = &authoredMesh{}
		m.meshes[key] = cache
	}
	if cache.revision == 0 || cache.seen != m.navFrame {
		cache.seen = m.navFrame
		m.refreshMesh(group, radius, cache)
	}
	return cache
}

func (entry *authoredMesh) Revision() uint64 { return entry.revision }
func (entry *authoredMesh) QueryPath(start, goal mathx.Vec2, p QueryProfile, dst []mathx.Vec2) PathResult {
	if entry.err != nil {
		return PathResult{Status: NavInvalid, SourceRevision: entry.revision, Reason: entry.err.Error()}
	}
	return entry.mesh.QueryPath(start, goal, p, dst)
}

func (m *LevelManager) refreshMesh(group scene.NodeHandle, radius float32, cache *authoredMesh) {
	sc := m.scene
	if m.meshHash == nil {
		m.meshHash = rewind.NewHasher()
	}
	hash := m.meshHash
	hash.Reset()
	hash.F32(radius)
	count := 0
	for h := sc.FirstChild(group); !h.IsZero(); h = sc.NextSibling(h) {
		p, ok := scene.Get[PolygonMesh2D](sc, h)
		if !ok || !sc.EffectiveEnabled(h) {
			continue
		}
		count++
		if count > mesh.MaxRegions || len(p.Vertices) > mesh.MaxVertices {
			if cache.err != mesh.ErrBudget {
				m.navRevision++
				cache.revision = m.navRevision
			}
			cache.mesh, cache.err, cache.hash = nil, mesh.ErrBudget, [32]byte{}
			return
		}
		hash.Int(len(p.Vertices))
		world := sc.World(h)
		for _, c := range world {
			hash.F32(c)
		}
		for _, v := range p.Vertices {
			hash.F32(v.Position.X)
			hash.F32(v.Position.Y)
		}
	}
	digest := hash.Sum()
	if cache.hash == digest {
		return
	}
	cache.hash = digest
	cache.mesh, cache.err = BakeSceneNavMesh(sc, group, radius)
	m.navRevision++
	cache.revision = m.navRevision
	if cache.mesh != nil {
		cache.mesh.RevisionCounter = m.navRevision
	}
}

// BakeSceneNavMesh reads enabled polygon children at their current world transforms.
func BakeSceneNavMesh(sc *scene.Scene, group scene.NodeHandle, radius float32) (*NavMesh2D, error) {
	if sc == nil || !sc.IsAlive(group) || !sc.HasTag(group, "NavMesh") {
		return nil, fmt.Errorf("select a NavMesh group")
	}
	var outlines [][]mathx.Vec2
	for h := sc.FirstChild(group); !h.IsZero(); h = sc.NextSibling(h) {
		p, ok := scene.Get[PolygonMesh2D](sc, h)
		if !ok || !sc.EffectiveEnabled(h) {
			continue
		}
		if len(outlines) >= mesh.MaxRegions || len(p.Vertices) > mesh.MaxVertices {
			return nil, mesh.ErrBudget
		}
		points := make([]mathx.Vec2, len(p.Vertices))
		world := sc.World(h)
		for i, v := range p.Vertices {
			points[i] = world.Apply(v.Position)
		}
		outlines = append(outlines, points)
	}
	return BakeNavMesh2D(outlines, radius)
}

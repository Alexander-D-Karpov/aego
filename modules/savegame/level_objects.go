package savegame

import (
	"fmt"

	"go.akarpov.ru/aego/contracts/persistence"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/savegame/save"
	"go.akarpov.ru/aego/scene"
)

func (s *Service) levelOwner(h scene.NodeHandle) ids.NodeID {
	if levels, ok := engine.ServiceOf[persistence.LevelOwnership](s.world, "tiles.levels"); ok {
		return levels.LevelOwner(h)
	}
	return ids.NodeID{}
}

func (s *Service) captureSpawn(h scene.NodeHandle, prefab ids.AssetID, pid ids.NodeID) *aetext.Node {
	n := &aetext.Node{Head: "spawned", Label: pid.String()}
	w := save.NewWriter(n, s)
	w.Asset("prefab", prefab)
	if parent := s.scene.Parent(h); parent != s.scene.Root() {
		if v, ok := s.RefValue(parent); ok {
			n.Fields = append(n.Fields, aetext.Field{Name: "parent", Value: v})
		}
	}
	s.content(h, n, true)
	s.children(h, h, n)
	return n
}

func (s *Service) CaptureLevelObjects(level ids.NodeID, authored []ids.NodeID, unloading bool) (*aetext.Node, error) {
	if unloading {
		s.collectSaves(level)
		defer clear(s.writers)
	}
	out := &aetext.Node{Head: "objects"}
	for _, id := range authored {
		h := s.scene.Handle(id)
		if h.IsZero() || !s.scene.IsAlive(h) {
			continue
		}
		n := &aetext.Node{Head: "authored", Label: id.String()}
		s.components(h, n)
		s.scriptFields(h, n)
		if w := s.writers[h]; w != nil && !w.Empty() {
			n.Blocks = append(n.Blocks, w.Node())
		}
		if hasContent(n) {
			out.Blocks = append(out.Blocks, n)
		}
	}
	sp := s.spawner()
	if sp == nil {
		return out, nil
	}
	var nodes map[scene.NodeHandle]*aetext.Node
	sp.EachSpawned(func(h scene.NodeHandle, prefab ids.AssetID, pid ids.NodeID) {
		if s.levelOwner(h) != level {
			return
		}
		if nodes == nil {
			nodes = make(map[scene.NodeHandle]*aetext.Node)
		}
		nodes[h] = s.captureSpawn(h, prefab, pid)
	})
	if len(nodes) == 0 {
		return out, nil
	}
	// Preorder puts a spawned parent before another spawn attached to it.
	for _, h := range s.scene.PreOrder() {
		if n := nodes[h]; n != nil {
			out.Blocks = append(out.Blocks, n)
		}
	}
	return out, nil
}

func (s *Service) RestoreLevelObjects(level ids.NodeID, saved *aetext.Node) (err error) {
	if saved == nil || len(saved.Blocks) == 0 {
		return nil
	}
	if err := persistence.ValidateLevelObjects(saved); err != nil {
		return err
	}
	sp := s.spawner()
	var authored []placed
	objects := make([]placed, 0, len(saved.Blocks))
	var created []scene.NodeHandle
	defer func() {
		if err != nil {
			for _, h := range created {
				if s.scene.IsAlive(h) {
					s.scene.Destroy(h)
				}
			}
			s.scene.Flush()
		}
	}()
	for _, n := range saved.Blocks {
		if n.Head == "authored" {
			id, err := ids.ParseNodeID(n.Label)
			h := s.scene.Handle(id)
			if err != nil || h.IsZero() || s.levelOwner(h) != level {
				return fmt.Errorf("missing saved node %s in level %s", n.Label, level)
			}
			authored = append(authored, placed{h, n})
			continue
		}
		if sp == nil {
			return fmt.Errorf("level %s requires the spawn service", level)
		}
		pid, _ := ids.ParseNodeID(n.Label)
		r := save.NewReader(n, s)
		parent, ok := r.Ref("parent")
		if !ok || s.levelOwner(parent) != level {
			return fmt.Errorf("level %s: missing parent of saved object %s", level, pid)
		}
		prefab := r.Asset("prefab")
		if prefab.IsZero() {
			return fmt.Errorf("missing prefab for %s", pid)
		}
		h, existing := sp.ByPersistentID(pid)
		if existing {
			if s.scene.Parent(h) != parent {
				return fmt.Errorf("saved object %s belongs to a different parent", pid)
			}
		} else {
			h, err = sp.SpawnAs(prefab, parent, mathx.Vec2{}, 0, pid)
			if err != nil {
				return fmt.Errorf("restore level object %s: %w", pid, err)
			}
			created = append(created, h)
		}
		objects = append(objects, placed{h, n})
	}
	if ps := s.scripts(); ps != nil {
		ps.Prepare()
	}
	for _, p := range authored {
		s.applyContent(p.h, p.n)
	}
	for _, p := range objects {
		s.applySpawnContent(p)
	}
	if !s.loadingSlot {
		s.emitLoad(level)
		s.applied = true
	}
	return nil
}

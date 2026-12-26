package commands

import (
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

func ReplaceNode(s *scene.Scene, node, parent ids.NodeID, index int, data []byte, lib *sceneio.Library) (scene.NodeHandle, error) {
	return replaceNode(s, node, parent, index, data, lib, false)
}

// ReplaceNodeStrict rejects unresolved prefabs and colliding stable IDs in a staged edit.
func ReplaceNodeStrict(s *scene.Scene, node, parent ids.NodeID, index int, data []byte, lib *sceneio.Library) (scene.NodeHandle, error) {
	return replaceNode(s, node, parent, index, data, lib, true)
}

func replaceNode(s *scene.Scene, node, parent ids.NodeID, index int, data []byte, lib *sceneio.Library, strict bool) (scene.NodeHandle, error) {
	if h := s.Handle(node); !h.IsZero() && s.IsAlive(h) {
		s.Destroy(h)
	}
	s.Flush()
	p, err := parentOf(s, parent)
	if err != nil {
		return scene.NodeHandle{}, err
	}
	created, _, err := sceneio.LoadInto(s, p, data, "replace", sceneio.LoadOptions{KeepIDs: true, Strict: strict, Prefabs: lib})
	if err != nil {
		return scene.NodeHandle{}, err
	}
	for _, h := range created {
		if s.Parent(h) != p {
			continue
		}
		if index >= 0 {
			if err := s.Reparent(h, p, index); err != nil {
				return h, err
			}
			s.Flush()
		}
		return h, nil
	}
	return scene.NodeHandle{}, errs.New(errs.EditorCommand, "replacement has no root node")
}

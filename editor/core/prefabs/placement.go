package prefabs

import (
	"bytes"
	"fmt"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/history"
	"go.akarpov.ru/aego/editor/core/history/commands"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/sceneio"
)

// Store the published instance mappings in history so repeated Redo restores the same IDs even for descendants first created in a sibling instance.
type instanceImages struct{ before, after []byte }

type instanceApply struct {
	svc    *Service
	doc    *document.SceneDocument
	file   fileChange
	saving *document.SceneDocument
	src    *source
	label  string
	images map[instanceNode]instanceImages
}

func (c *instanceApply) Label() string              { return c.label }
func (c *instanceApply) Merge(history.Command) bool { return false }
func (c *instanceApply) Do(history.Target) error {
	return fmt.Errorf("prefab apply requires standalone publication")
}
func (c *instanceApply) Undo(history.Target) error {
	return fmt.Errorf("prefab undo requires standalone publication")
}
func (c *instanceApply) PrepareUndo(t history.Target) (func() (bool, error), error) {
	return c.prepare(t, false)
}
func (c *instanceApply) PrepareRedo(t history.Target) (func() (bool, error), error) {
	return c.prepare(t, true)
}

func (c *instanceApply) prepare(t history.Target, forward bool) (func() (bool, error), error) {
	return c.svc.prepareFileEdit(t, c.doc, c.file, forward, c.saving, func(from, to *sceneio.Library) (*fileSceneEdit, error) {
		targets := c.svc.affected(from, map[ids.AssetID]bool{c.file.id: true}, true)
		first := c.images == nil
		if !first && len(targets) != len(c.images) {
			return nil, fmt.Errorf("affected prefab instances changed")
		}
		images := make(map[instanceNode]instanceImages, len(targets))
		grouped := make(map[*document.SceneDocument][]target)
		for _, item := range targets {
			grouped[item.doc] = append(grouped[item.doc], item)
		}
		var stages []*scene.PreparedEdit
		var edits []func() func()
		for _, doc := range c.svc.ctx.Docs.Docs() {
			items := grouped[doc]
			if len(items) == 0 {
				continue
			}
			stage, err := doc.Scene().PrepareEdit(func(draft *scene.Scene) error {
				for _, target := range items {
					key := instanceNode{doc.ID, target.node}
					im, known := c.images[key]
					block := target.block
					if first {
						im.before = block
						if c.src != nil && doc == c.doc && target.node == c.src.node {
							if !bytes.Equal(c.src.before, block) {
								return fmt.Errorf("source instance changed before Apply")
							}
							block = c.src.after
						}
					} else {
						expected, next := im.before, im.after
						if !forward {
							expected, next = im.after, im.before
						}
						if !known || !bytes.Equal(target.block, expected) {
							return fmt.Errorf("prefab instance changed since Apply: %s", target.node)
						}
						block = next
					}
					h, err := commands.ReplaceNodeStrict(draft, target.node, target.parent, target.index, block, to)
					if err != nil {
						return err
					}
					got := sceneio.SaveSubtreeWith(draft, h, to)
					if first {
						im.after = got
					} else if !bytes.Equal(got, block) {
						return fmt.Errorf("prefab no longer expands to the recorded instance")
					}
					images[key] = im
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			stages = append(stages, stage)
			edits = append(edits, func() func() {
				fire := stage.Publish()
				if doc != c.doc {
					doc.MarkDirty()
				}
				return fire
			})
		}
		if c.src != nil {
			if _, ok := images[instanceNode{c.doc.ID, c.src.node}]; !ok {
				return nil, fmt.Errorf("source prefab instance is no longer open")
			}
		}
		return &fileSceneEdit{
			current: func() bool {
				for _, stage := range stages {
					if !stage.Current() {
						return false
					}
				}
				return true
			},
			publish: func() func() {
				c.images = images
				return publishDocumentEdits(edits)
			},
		}, nil
	})
}

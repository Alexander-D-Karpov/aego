//go:build !aego_runtime

package audio

import (
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/scene"
)

// SceneOutputs includes disabled nodes, which can start playing later.
func SceneOutputs(sc *scene.Scene, visit func(node scene.NodeHandle, output string, zone *AudioZone2D)) {
	if _, ok := sc.Registry().ByName(NameSource); ok {
		scene.Store[AudioSource2D](sc).EachAll(func(h scene.NodeHandle, c *AudioSource2D) {
			if c.Output != "" {
				visit(h, c.Output, nil)
			}
		})
	}
	if _, ok := sc.Registry().ByName(NameZone); ok {
		scene.Store[AudioZone2D](sc).EachAll(func(h scene.NodeHandle, c *AudioZone2D) {
			if c.Room != "" {
				visit(h, c.Room, c)
			}
		})
	}
}

// EventOutput reads the local override. Base documents own their own references.
func EventOutput(src []byte, path string) (string, error) {
	doc, err := data.ParseDoc(src, path)
	if err != nil || doc.Type != NameEvent {
		return "", err
	}
	for _, f := range doc.Fields {
		if f.Name == "output" {
			return f.Value.Str, nil
		}
	}
	return "", nil
}

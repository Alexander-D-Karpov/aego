package editor

import (
	"fmt"
	"image"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/modules/gameui"
	"go.akarpov.ru/aego/scene"
)

type sequenceLayers struct {
	*gameui.ScreenCapture
	engine *engine.Engine
	hud    bool
	images []context.SequenceImage
}

func installSequenceLayers(ed *context.Editor) {
	ed.SequenceLayers = func(w *engine.World, sc *scene.Scene, language string, hud bool) (context.SequenceLayers, error) {
		l := &sequenceLayers{engine: ed.Engine, hud: hud}
		preview, err := gameui.NewScreenCapture(w, sc, language, l)
		if err != nil {
			return nil, err
		}
		l.ScreenCapture = preview
		return l, nil
	}
}

func (l *sequenceLayers) VideoFrame(root scene.NodeHandle, name string) (*image.RGBA, float32) {
	for _, v := range l.images {
		if v.Root == root && v.Element == name {
			return v.Frame, v.Weight
		}
	}
	return nil, 0
}

func (l *sequenceLayers) Draw(images []context.SequenceImage, captions []string, elapsed float32) error {
	l.images = images
	defer func() { l.images = nil }()
	if len(images) > 4 {
		return fmt.Errorf("sequence: %d movies exceed the 4 visible stream limit", len(images))
	}
	return l.ScreenCapture.Render(l.engine, l.hud, captions, elapsed)
}

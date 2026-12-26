//go:build js

package editor

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/ext"
	"go.akarpov.ru/aego/ui/core"
)

type takeControls struct{}

func registerTakes(*ext.Registry, *context.Editor)                              {}
func (takeControls) close(*timeline)                                            {}
func (takeControls) draw(_ *timeline, _ *core.Context, r mathx.Rect) mathx.Rect { return r }

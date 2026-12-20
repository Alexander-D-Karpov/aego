//go:build js

package editor

import (
	"aego/core/mathx"
	"aego/editor/core/context"
	"aego/editor/ext"
	"aego/ui/core"
)

type takeControls struct{}

func registerTakes(*ext.Registry, *context.Editor)                              {}
func (takeControls) close(*timeline)                                            {}
func (takeControls) draw(_ *timeline, _ *core.Context, r mathx.Rect) mathx.Rect { return r }

package camera2d

import (
	"aego/core/mathx"
	"aego/render/view"
	"aego/scene"
)

const (
	ServiceID         = "camera2d.adjust"
	AccessibilityKind = "camera2d.accessibility"
)

type Adjuster interface {
	Adjust(node scene.NodeHandle, v view.View) view.View
}

type Viewer interface {
	ViewCenter() (mathx.Vec2, bool)
}

type Accessibility struct {
	ScreenShake   string
	ReducedMotion string
}

// Layout chooses a complete set of views before a renderer extracts any of them.
type Layout interface {
	LocalViews() bool
	OutputSeat(scene.NodeHandle) int
	BeginViews(active uint8)
	Place(node scene.NodeHandle, v view.View, width, height int) (view.View, bool)
}

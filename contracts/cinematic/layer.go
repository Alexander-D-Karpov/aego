// Package cinematic exposes temporary, world-local presentation channels to render consumers.
package cinematic

import (
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
)

const ServiceID = "cinematic.frame"

// Blend composes fades over a base that may change during playback.
type Blend struct{ Offset, Coverage float32 }

func (b *Blend) Add(value, weight float32) {
	b.Offset = b.Offset*(1-weight) + value*weight
	b.Coverage += (1 - b.Coverage) * weight
}
func (b Blend) Apply(base float32) float32 { return base*(1-b.Coverage) + b.Offset }

type Sprite struct {
	Frame                   ids.AssetID
	Red, Green, Blue, Alpha Blend
	Width, Height           Blend
	FlipX, FlipY, Visible   Switch
}

func (b Sprite) Tint(c mathx.Color) mathx.Color {
	return mathx.Color{R: b.Red.Apply(c.R), G: b.Green.Apply(c.G), B: b.Blue.Apply(c.B), A: b.Alpha.Apply(c.A)}
}
func (b Sprite) Size(s mathx.Vec2) mathx.Vec2 {
	return mathx.V2(b.Width.Apply(s.X), b.Height.Apply(s.Y))
}

type Switch uint8

const (
	Inherit Switch = iota
	Off
	On
)

func (s Switch) Apply(base bool) bool { return s == On || s == Inherit && base }

// Shot addresses one physical output or a virtual camera on its own output.
type Shot struct {
	Node              scene.NodeHandle
	Weight            float32
	X, Y, Angle, Zoom Blend
	Active            Switch
	Virtual           bool
}

type Layer interface {
	Sprite(scene.NodeHandle) (Sprite, bool)
	Shots() []Shot
}

func (b Shot) Apply(pos mathx.Vec2, angle, zoom float32) (mathx.Vec2, float32, float32) {
	return mathx.V2(b.X.Apply(pos.X), b.Y.Apply(pos.Y)), b.Angle.Apply(angle), b.Zoom.Apply(zoom)
}

const AnimationService = "cinematic.animation"

// Animation queues registered clip events on the actor's ordinary animation service.
type Animation interface {
	QueueClipEvent(scene.NodeHandle, string, float32, bool)
}

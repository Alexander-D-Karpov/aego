package uidoc

import (
	"fmt"
	"math"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
)

// Surface maps a point in window or CSS coordinates to the final backing pixels.
type Surface struct {
	Input, Pixels, Safe mathx.Rect
}

type Scaling struct {
	Mode       string
	Match      float32
	Responsive bool
}

func (s *Scaling) parse(n *aetext.Node) error {
	if f, ok := n.Field("scaleMode"); ok {
		if f.Kind != aetext.VIdent || (f.Ident != "fit" && f.Ident != "constant" && f.Ident != "match") {
			return fmt.Errorf("scaleMode requires fit, constant or match")
		}
		s.Mode = f.Ident
	}
	if f, ok := n.Field("matchHeight"); ok {
		if !scalar(f, &s.Match, 0, 1) {
			return fmt.Errorf("matchHeight must be in [0,1]")
		}
	}
	if f, ok := n.Field("responsive"); ok {
		if f.Kind != aetext.VBool {
			return fmt.Errorf("responsive requires a boolean")
		}
		s.Responsive = f.Bool
	}
	return nil
}

type Viewport struct {
	Input, Pixels, Output, Canvas, Safe mathx.Rect
	Scale, TextScale                    float32
}

func validSize(r mathx.Rect) bool {
	return r.W > 0 && r.H > 0 && r.W <= 1<<24 && r.H <= 1<<24 && math.Abs(float64(r.X)) <= 1<<24 && math.Abs(float64(r.Y)) <= 1<<24
}

func mapped(p mathx.Vec2, from, to mathx.Rect) mathx.Vec2 {
	return mathx.Vec2{X: to.X + (p.X-from.X)*to.W/from.W, Y: to.Y + (p.Y-from.Y)*to.H/from.H}
}

func edge(x float32) float32 { return float32(math.Round(float64(x))) }

// Fraction uses the same rounded endpoint on both sides of a shared boundary.
func Fraction(r, part mathx.Rect) mathx.Rect {
	x, y := edge(r.X+part.X*r.W), edge(r.Y+part.Y*r.H)
	return mathx.Rect{X: x, Y: y, W: max(0, edge(r.X+(part.X+part.W)*r.W)-x), H: max(0, edge(r.Y+(part.Y+part.H)*r.H)-y)}
}

func (d *Document) Viewport(s Surface, output mathx.Rect, player, text, padding float32) Viewport {
	if !validSize(s.Input) || !validSize(s.Pixels) || !validSize(output) || !(player > 0 && player <= 16 && text > 0 && text <= 16 && padding >= 0 && padding <= 1<<20) {
		return Viewport{}
	}
	output = intersect(output, s.Pixels)
	if !validSize(output) {
		return Viewport{}
	}
	x, y := output.W/d.Size.X, output.H/d.Size.Y
	scale := min(x, y)
	switch d.Scaling.Mode {
	case "constant":
		scale = s.Pixels.W / s.Input.W
	case "match":
		scale = float32(math.Exp((1-float64(d.Scaling.Match))*math.Log(float64(x)) + float64(d.Scaling.Match)*math.Log(float64(y))))
	}
	scale *= player
	if !(scale > 0 && scale < 1<<28) {
		return Viewport{}
	}
	full := mathx.Rect{X: output.X / scale, Y: output.Y / scale, W: output.W / scale, H: output.H / scale}
	v := Viewport{Input: s.Input, Pixels: s.Pixels, Output: output, Scale: scale, TextScale: text, Canvas: full}
	if !d.Scaling.Responsive {
		v.Canvas = mathx.Rect{X: full.X + (full.W-d.Size.X)*.5, Y: full.Y + (full.H-d.Size.Y)*.5, W: d.Size.X, H: d.Size.Y}
	}
	safe := output
	if s.Safe != (mathx.Rect{}) {
		if !validSize(s.Safe) {
			return Viewport{}
		}
		a := mapped(mathx.Vec2{X: s.Safe.X, Y: s.Safe.Y}, s.Input, s.Pixels)
		b := mapped(mathx.Vec2{X: s.Safe.X + s.Safe.W, Y: s.Safe.Y + s.Safe.H}, s.Input, s.Pixels)
		safe = intersect(output, mathx.Rect{X: a.X, Y: a.Y, W: b.X - a.X, H: b.Y - a.Y})
	}
	v.Safe = mathx.Rect{X: safe.X/scale + padding, Y: safe.Y/scale + padding, W: max(0, safe.W/scale-2*padding), H: max(0, safe.H/scale-2*padding)}
	return v
}

func (v Viewport) Pointer(p mathx.Vec2) (mathx.Vec2, bool) {
	if v.Scale <= 0 {
		return mathx.Vec2{}, false
	}
	q := mapped(p, v.Input, v.Pixels)
	return q.Scale(1 / v.Scale), v.Output.Contains(q)
}

func (v Viewport) ToInput(p mathx.Vec2) mathx.Vec2 {
	if v.Scale <= 0 {
		return mathx.Vec2{}
	}
	return mapped(p.Scale(v.Scale), v.Pixels, v.Input)
}

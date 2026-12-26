package uidoc

import "go.akarpov.ru/aego/core/mathx"

// DirectionalScore orders candidates by lane, distance to their nearest edge and centre.
type DirectionalScore struct {
	Outside       bool
	Gap, Distance float32
}

func (a DirectionalScore) Before(b DirectionalScore) bool {
	if a.Outside != b.Outside {
		return !a.Outside
	}
	if a.Gap != b.Gap {
		return a.Gap < b.Gap
	}
	return a.Distance < b.Distance
}

func Score(from, to mathx.Rect, vertical, reverse bool) (DirectionalScore, bool) {
	a, b := from.Center(), to.Center()
	along, cross := b.X-a.X, b.Y-a.Y
	length, width := (from.W+to.W)/2, (from.H+to.H)/2
	if vertical {
		along, cross = cross, along
		length, width = width, length
	}
	if reverse {
		along = -along
	}
	if along <= 0 {
		return DirectionalScore{}, false
	}
	lateral := mathx.Abs(cross) - width
	return DirectionalScore{lateral >= 0, max(0, along-length) + max(0, lateral), along*along + cross*cross}, true
}

// PopupBounds tries below the anchor first, then above, and fits the result to the safe area.
func PopupBounds(area, anchor mathx.Rect, size mathx.Vec2, gap float32) mathx.Rect {
	w, h := min(max(0, size.X), area.W), min(max(0, size.Y), area.H)
	x, y := anchor.X, anchor.Y+anchor.H+gap
	if y+h > area.Y+area.H && anchor.Y-area.Y > area.Y+area.H-anchor.Y-anchor.H {
		y = anchor.Y - h - gap
	}
	return mathx.Rect{X: max(area.X, min(x, area.X+area.W-w)), Y: max(area.Y, min(y, area.Y+area.H-h)), W: w, H: h}
}

package localplay

import "go.akarpov.ru/aego/core/mathx"

type Viewports [MaxSeats]mathx.Rect

// Divide uses top-left pixel boundaries. Shared cameras use the full target and divide only the HUD.
func Divide(mode string, active uint8, width, height int, manual Viewports) (Viewports, bool) {
	var out Viewports
	if width <= 0 || height <= 0 || active>>MaxSeats != 0 {
		return out, false
	}
	if mode == "manual" {
		for p, a := range manual {
			if active&(1<<p) == 0 {
				continue
			}
			if !(a.X >= 0 && a.Y >= 0 && a.W > 0 && a.H > 0 && a.X+a.W <= 1 && a.Y+a.H <= 1) {
				return Viewports{}, false
			}
			x, y := int(a.X*float32(width)), int(a.Y*float32(height))
			w, h := int((a.X+a.W)*float32(width))-x, int((a.Y+a.H)*float32(height))-y
			if w < 1 || h < 1 {
				return Viewports{}, false
			}
			b := pixels(x, y, w, h)
			for q, other := range manual[:p] {
				if active&(1<<q) != 0 && a.X < other.X+other.W && other.X < a.X+a.W && a.Y < other.Y+other.H && other.Y < a.Y+a.H {
					return Viewports{}, false
				}
			}
			out[p] = b
		}
		return out, true
	}
	if mode == "auto" || mode == "shared" {
		if width >= height {
			mode = "vertical"
		} else {
			mode = "horizontal"
		}
	}
	if mode != "vertical" && mode != "horizontal" {
		return out, false
	}
	var players [MaxSeats]int
	n := 0
	for p := range MaxSeats {
		if active&(1<<p) != 0 {
			players[n] = p
			n++
		}
	}
	x, y := width/2, height/2
	switch n {
	case 1:
		out[players[0]] = pixels(0, 0, width, height)
	case 2:
		if mode == "vertical" {
			out[players[0]] = pixels(0, 0, x, height)
			out[players[1]] = pixels(x, 0, width-x, height)
		} else {
			out[players[0]] = pixels(0, 0, width, y)
			out[players[1]] = pixels(0, y, width, height-y)
		}
	case 3, 4:
		if n == 3 {
			out[players[0]] = pixels(0, 0, width, y)
		} else {
			out[players[0]] = pixels(0, 0, x, y)
			out[players[1]] = pixels(x, 0, width-x, y)
		}
		out[players[n-2]] = pixels(0, y, x, height-y)
		out[players[n-1]] = pixels(x, y, width-x, height-y)
	}
	for _, p := range players[:n] {
		if out[p].W == 0 || out[p].H == 0 {
			return Viewports{}, false
		}
	}
	return out, true
}
func pixels(x, y, w, h int) mathx.Rect {
	return mathx.Rect{X: float32(x), Y: float32(y), W: float32(w), H: float32(h)}
}
func (areas Viewports) At(point mathx.Vec2) int {
	for p, a := range areas {
		if point.X >= a.X && point.X < a.X+a.W && point.Y >= a.Y && point.Y < a.Y+a.H {
			return p
		}
	}
	return -1
}

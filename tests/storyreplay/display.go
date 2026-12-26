package storyreplay

import (
	"bytes"
	"image"
	"image/png"
	"math"

	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/contracts/localplay"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/gameui"
	actions "go.akarpov.ru/aego/modules/input"
	"go.akarpov.ru/aego/modules/narrative"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/scene"
)

// FilmDisplay records the presented frame, including the portion outside the selected player's screen.
type FilmDisplay struct {
	Mode               string
	Width, Height, DPR int
	Owner              int32
	Output             mathx.Rect
	Sun, Stray         int
	ColorError         float64
}

type blankFilm struct{ picture *image.RGBA }

func (blank blankFilm) VideoFrame(_ scene.NodeHandle, name string) (*image.RGBA, float32) {
	if name == "Feed" {
		return blank.picture, 1
	}
	return nil, 0
}

func (r *crewRun) displays() {
	if r.err != nil {
		return
	}
	root, ok := scene.Get[gameui.UIRoot](r.Scene, r.owner())
	limiter, canLimit := r.Engine.Window().(platform.PixelRatioLimiter)
	if !ok || !canLimit {
		r.check(false, "expected a receiver with browser pixel ratio control")
		return
	}
	r.wait("", "storm", true)
	for _, test := range []struct {
		mode    string
		player  int32
		density int
	}{{"shared", -1, 1}, {"horizontal", 1, 2}, {"vertical", 0, 2}} {
		if r.err != nil {
			return
		}
		root.Player = test.player
		limiter.SetMaxPixelRatio(float64(test.density))
		r.check(actions.Of(r.Engine.MainWorld()).SetLayout(test.mode, localplay.Viewports{}), "cannot select %s", test.mode)
		r.advance(4)
		world := r.Engine.MainWorld()
		world.Time.SetPaused(true)
		r.advance(2)
		// Keep the geometry and draw order fixed while substituting a blank frame.
		original, _ := narrative.Of(world).VideoFrame(r.owner(), "Feed")
		if original == nil {
			r.check(false, "missing decoder frame")
			return
		}
		blank := image.NewRGBA(original.Rect)
		for i := 3; i < len(blank.Pix); i += 4 {
			blank.Pix[i] = 255
		}
		world.SetView(cinematic.VideoID, cinematic.Pictures(blankFilm{blank}))
		r.advance(1)
		// The first synchronous read can switch Canvas 2D rasterization paths.
		read := func() *image.RGBA {
			var img *image.RGBA
			r.Engine.CaptureFrame(func(f *image.RGBA, err error) { img = f; r.check(err == nil && f != nil, "readback %v", err) })
			r.advance(1)
			return img
		}
		read()
		baseline := read()
		stable := read()
		if r.err != nil {
			return
		}
		r.check(bytes.Equal(baseline.Pix, stable.Pix), "%s unstable video baseline", test.mode)
		world.SetView(cinematic.VideoID, cinematic.Pictures(narrative.Of(world)))
		frame := read()
		if r.err != nil {
			return
		}
		inspect, err := r.host().InspectAddress(gameui.Address{Element: "15100000000000000000000000000040"})
		movie, alpha := narrative.Of(r.Engine.MainWorld()).VideoFrame(r.owner(), "Feed")
		if err != nil || baseline == nil || frame == nil || movie == nil || alpha != 1 || !inspect.Info.Visible || inspect.Info.Owner != int(test.player) {
			r.check(false, "%s missing movie, owner %d, visible %v, alpha %.2f: %v", test.mode, inspect.Info.Owner, inspect.Info.Visible, alpha, err)
			return
		}
		var shot bytes.Buffer
		if err := png.Encode(&shot, frame); err != nil {
			r.err = err
			return
		}
		r.result.Screens = append(r.result.Screens, shot.Bytes())
		w, h := frame.Rect.Dx(), frame.Rect.Dy()
		obs := FilmDisplay{Mode: test.mode, Width: w, Height: h, DPR: test.density, Owner: test.player, Output: inspect.Viewport.Output}
		out := mathx.Rect{W: float32(w), H: float32(h)}
		switch test.mode {
		case "vertical":
			out.W = float32(w / 2)
		case "horizontal":
			out.Y = float32(h / 2)
			out.H -= out.Y
		}
		r.check(w == 645*test.density && h == 387*test.density && out == obs.Output, "%s unexpected output %+v", test.mode, obs)
		b := inspect.Info.Bounds
		scale := inspect.Viewport.Scale
		fit := min(b.W/float32(movie.Rect.Dx()), b.H/float32(movie.Rect.Dy()))
		width, height := fit*float32(movie.Rect.Dx())*scale, fit*float32(movie.Rect.Dy())*scale
		x0, y0 := (b.X+b.W/2)*scale-width/2, (b.Y+b.H/2)*scale-height/2
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := frame.RGBAAt(x, y)
				if !out.Contains(mathx.Vec2{X: float32(x), Y: float32(y)}) && c != baseline.RGBAAt(x, y) {
					obs.Stray++
				}
				if c.R < 220 || c.G < 190 || c.B > 205 || c.B < 60 {
					continue
				}

				u, v := (float32(x)-x0)/width, (float32(y)-y0)/height
				if u > .64 && u < .76 && v > .18 && v < .41 {
					obs.Sun++
				}
			}
		}
		// Compare the asymmetric sky, towers, lamp and ground to the actual decoded frame.
		for y := 0; y < 18; y++ {
			for x := 0; x < 32; x++ {
				px, py := int(x0+width*(float32(x)+.5)/32), int(y0+height*(float32(y)+.5)/18)
				want := movie.RGBAAt((2*x+1)*movie.Rect.Dx()/64, (2*y+1)*movie.Rect.Dy()/36)
				got := frame.RGBAAt(px, py)
				obs.ColorError += (math.Abs(float64(want.R)-float64(got.R)) + math.Abs(float64(want.G)-float64(got.G)) + math.Abs(float64(want.B)-float64(got.B))) / (3 * 32 * 18)
			}
		}
		r.check(obs.Sun >= 20 && obs.Stray == 0 && obs.ColorError < 12, "video orientation, color or viewport: %+v, rect %.1f %.1f %.1f %.1f", obs, x0, y0, width, height)
		world.Time.SetPaused(false)
		r.advance(2)
		r.result.Displays = append(r.result.Displays, obs)
	}
	r.tap("skip")
}

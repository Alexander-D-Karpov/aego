package inputactions

import "aego/platform/input"

const RouterID = "inputactions.router"

// Claims hide specific controls during action evaluation without mutating platform input.
type Claims interface {
	Key(input.Scancode)
	Mouse(input.Button)
	Wheel()
	Pad(slot int, button input.PadButton)
}

type Surface struct {
	Width, Height      int
	Density            float32
	LogicalW, LogicalH int
	SafeInsets         [4]float32
}

// Router sees each player's current assignment before action recording and fixed buffering.
type Router interface {
	BeginInput(Surface)
	Route(player int, keyboard bool, pads uint8, state *input.State, claims Claims)
}

// Package scenario describes the source locations and timing of a test before execution.
package scenario

const (
	WaitTimeout = "scenario.wait_timeout"
	FrameLimit  = "scenario.frame_limit"
)

type Plan struct {
	Version            int
	ID, Scene, Seed    string
	FPS                int `json:",omitempty"`
	FixedHz, MaxFrames int
	NeedsRender        bool
	Steps              []Step
	Line               int    `json:",omitempty"`
	Error              string `json:",omitempty"`
}

type Step struct {
	Line, Frame, Tick          int
	Phase, Kind, Target, Value string
	WithinFrames               int `json:",omitempty"`
}

type Inspect func(file string, source []byte) Plan

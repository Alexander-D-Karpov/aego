package inputactions

import "go.akarpov.ru/aego/platform/input"

const BindingEditorID = "inputactions.bindingEditor"

// BindingEditor prepares edits for the caller's profile draft. It never installs a binding.
type BindingEditor interface {
	Controls(player int) []ControlInfo
	BeginCapture(player int, action, mode string, in *input.State) (CaptureSession, error)
	Plan(player int, action string, slot int, candidate string, current func(string) []string) (Proposal, error)
}
type ControlInfo struct {
	Setting, Action, Kind   string
	Contexts, Glyphs, Slots []string
}
type CaptureSession interface {
	Poll(*input.State, float32) (string, error)
	Step() (int, int)
	Cancel()
}
type Replacement struct {
	Setting string
	Slots   []string
}
type Proposal struct {
	Conflicts     []string
	Replace, Swap []Replacement
}

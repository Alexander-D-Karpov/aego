package platform

import "go.akarpov.ru/aego/platform/input"

type EventKind uint8

const (
	EvQuit EventKind = iota
	EvWindowResized
	EvWindowFocusGained
	EvWindowFocusLost
	EvWindowMinimized
	EvWindowRestored
	EvKeyDown
	EvKeyUp
	EvTextInput
	EvMouseMove
	EvMouseDown
	EvMouseUp
	EvMouseWheel
	EvTextEditing
	EvDropBegin
	EvDropFile
	EvDropText
	EvDropComplete
	EvPadAdded
	EvPadRemoved
	EvPadButtonDown
	EvPadButtonUp
	EvPadAxis
	EvAudioDeviceAdded
	EvAudioDeviceRemoved
	EvAudioDeviceFormatChanged
	EvSystemTheme
)

var eventKindNames = [...]string{
	"Quit", "WindowResized", "WindowFocusGained", "WindowFocusLost",
	"WindowMinimized", "WindowRestored", "KeyDown", "KeyUp", "TextInput",
	"MouseMove", "MouseDown", "MouseUp", "MouseWheel",
	"TextEditing", "DropBegin", "DropFile", "DropText", "DropComplete",
	"PadAdded", "PadRemoved", "PadButtonDown", "PadButtonUp", "PadAxis",
	"AudioDeviceAdded", "AudioDeviceRemoved", "AudioDeviceFormatChanged",
	"SystemTheme",
}

func (k EventKind) String() string {
	if int(k) < len(eventKindNames) {
		return eventKindNames[k]
	}
	return "Unknown"
}

type Event struct {
	Kind      EventKind
	Key       input.KeyEvent
	Mouse     input.MouseEvent
	Text      [32]byte
	TextN     uint8
	Str       string
	EditStart int32
	EditLen   int32
	Window    WindowMetrics
	Pad       input.PadEvent
	Audio     AudioDevice
}

// SetText keeps one submission intact when it exceeds the inline storage.
func (e *Event) SetText(text string) {
	e.Str, e.TextN = "", 0
	if len(text) > len(e.Text) {
		e.Str = text
		return
	}
	e.TextN = uint8(copy(e.Text[:], text))
}

func (e *Event) TextBytes() []byte {
	if e.Str != "" {
		return []byte(e.Str)
	}
	return e.Text[:e.TextN]
}

func ApplyInput(s *input.State, ev Event) {
	switch ev.Kind {
	case EvKeyDown:
		s.ApplyKeyDown(ev.Key.Scan, ev.Key.Key, ev.Key.Mods, ev.Key.Repeat)
	case EvKeyUp:
		s.ApplyKeyUp(ev.Key.Scan, ev.Key.Key, ev.Key.Mods)
	case EvMouseMove:
		s.ApplyMouseMove(ev.Mouse.Pos, ev.Mouse.Delta)
	case EvMouseDown, EvMouseUp:
		s.ApplyPointer(ev.Mouse, ev.Kind == EvMouseDown)
	case EvMouseWheel:
		s.ApplyScroll(ev.Mouse.Pos, ev.Mouse.Wheel, ev.Mouse.Precise, ev.Mouse.Flipped)
	case EvPadAdded:
		s.ApplyPadAdded(ev.Pad.ID, ev.Pad.Name)
	case EvPadRemoved:
		s.ApplyPadRemoved(ev.Pad.ID)
	case EvPadButtonDown:
		s.ApplyPadButton(ev.Pad.ID, ev.Pad.Button, true)
	case EvPadButtonUp:
		s.ApplyPadButton(ev.Pad.ID, ev.Pad.Button, false)
	case EvPadAxis:
		s.ApplyPadAxis(ev.Pad.ID, ev.Pad.Axis, ev.Pad.Value)
	case EvTextInput:
		s.ApplyText(ev.TextBytes())
	case EvTextEditing:
		s.ApplyEditing(ev.Str, int(ev.EditStart), int(ev.EditLen))
	case EvWindowFocusLost:
		s.Reset()
	}
}

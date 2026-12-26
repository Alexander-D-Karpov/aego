package inputactions

import (
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/platform/input"
)

type TextEditor interface {
	TextInput() (bool, mathx.Rect, int)
}

const SystemMenuID = "inputactions.systemMenu"

type SystemMenu interface {
	Shortcut() string
	Opened() bool
	HandleInput(*input.State, bool)
}

// SettingsScreen lets a retained modal take ownership of the system menu when mounted.
type SettingsScreen interface {
	OpenPreferences() bool
	PreferencesOpen() bool
	ClosePreferences()
}
type MenuRouting interface{ InDocument() bool }

// ModalState tells the platform when a dialog owns pointer input instead of the virtual gamepad.
type ModalState interface{ ModalOpen() bool }

// MenuToggle handles a logical pause edge without polling live devices.
type MenuToggle interface{ ToggleMenu(player int) bool }

type Suspender interface{ SuspendInput() }

const RouterID = "inputactions.router"

// Claims hide specific controls during action evaluation without mutating platform input.
type Claims interface {
	Read(Navigation) Signal
	Take(Navigation)
	BlockGameplay()
	Glyph(string) string
	Key(input.Scancode)
	Mouse(input.Button)
	Wheel()
	Pad(slot int, button input.PadButton)
}

type Surface struct {
	Seconds            float32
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

package inputactions

import raw "go.akarpov.ru/aego/platform/input"

type DefaultControls struct {
	Key raw.Scancode
	Pad raw.PadButton
}

func DefaultNavigation(cmd Navigation) DefaultControls {
	if cmd >= NavigationCount {
		return DefaultControls{Pad: raw.PadButtonCount}
	}
	return defaultsUI[cmd]
}

var defaultsUI = [NavigationCount]DefaultControls{
	Cancel: {raw.KeyEscape, raw.PadB}, Menu: {0, raw.PadStart},
	Previous: {raw.KeyTab, raw.PadButtonCount}, Next: {raw.KeyTab, raw.PadButtonCount},
	Left: {raw.KeyLeft, raw.PadLeft}, Right: {raw.KeyRight, raw.PadRight},
	Up: {raw.KeyUp, raw.PadUp}, Down: {raw.KeyDown, raw.PadDown},
	Home: {raw.KeyHome, raw.PadButtonCount}, End: {raw.KeyEnd, raw.PadButtonCount},
	PageUp: {raw.KeyPageUp, raw.PadButtonCount}, PageDown: {raw.KeyPageDown, raw.PadButtonCount},
	PriorTab: {0, raw.PadLB}, NextTab: {0, raw.PadRB},
	Decrease: {0, raw.PadButtonCount}, Increase: {0, raw.PadButtonCount},
	Submit: {raw.KeyEnter, raw.PadA}, Join: {0, raw.PadStart},
}

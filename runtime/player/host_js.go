//go:build js

package player

import "syscall/js"

func (p *Player) SaveUnavailable() {
	if show := js.Global().Get("aegoSaveUnavailable"); show.Type() == js.TypeFunction {
		show.Invoke()
	}
}

const hostFiles = false

func (p *Player) watchInterrupt() func() {
	return func() {}
}

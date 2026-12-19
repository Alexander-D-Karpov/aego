package input

import (
	"strconv"
	"testing"

	"aego/contracts/inputactions"
	raw "aego/platform/input"
)

type resumeMenu struct {
	visible bool
	submits int
}

func (*resumeMenu) BeginInput(inputactions.Surface) {}
func (m *resumeMenu) Route(p int, kbm bool, pads uint8, _ *raw.State, claims inputactions.Claims) {
	if p != 0 || !m.visible {
		return
	}
	claims.BlockGameplay()
	if claims.Read(inputactions.Submit).Pressed {
		claims.Take(inputactions.Submit)
		m.submits++
		m.visible = false
	}
}

func TestSubmitWaitsForNeutralPerPlayer(t *testing.T) {
	for _, ticks := range []int{0, 1, 4} {
		t.Run(strconv.Itoa(ticks), func(t *testing.T) {
			cfg := one(act("Jump", Button, "Key.Space", "Pad.A"), act("UISubmit", Button, "Key.Space"))
			cfg.Players = 2
			r := newRig(t, cfg)
			r.in.ApplyPadAdded(7, "pad")
			r.s.Assign(0, DeviceKeyboard)
			r.s.Assign(1, 1)
			menu := &resumeMenu{visible: true}
			r.key(raw.KeySpace, true)
			r.in.ApplyPadButton(7, raw.PadA, true)
			total := [2]int{}
			frame := func(n int) {
				r.now += 1.0 / 60
				r.s.frameInput(r.in, Clock{Real: r.now, Game: r.now, Dt: 1.0 / 60, Next: r.tick + 1}, menu)
				for range n {
					r.tick++
					r.s.Tick()
					for i := range total {
						if r.s.PressedP(i, "Jump") {
							total[i]++
						}
					}
					r.s.EndTick()
				}
				r.in.BeginFrame()
			}
			frame(ticks)
			frame(3)
			if menu.submits != 1 || r.s.HeldP(0, "Jump") || r.s.BufferedP(0, "Jump", 1) || total != [2]int{0, 1} {
				t.Fatalf("menu=%+v jump=%v", menu, total)
			}
			r.key(raw.KeySpace, false)
			frame(0)
			r.key(raw.KeySpace, true)
			frame(2)
			if total != [2]int{1, 1} {
				t.Fatal(total)
			}
		})
	}
}

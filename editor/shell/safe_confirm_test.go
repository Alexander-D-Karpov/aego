package shell

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestSafeQuestionRoutesKeyboardWithoutImplicitDiscard(t *testing.T) {
	for _, tc := range []struct {
		name    string
		frames  [][]input.Scancode
		choices []int
	}{
		{"opening enter and cancel", [][]input.Scancode{{input.KeyEnter}, {input.KeyEnter}}, []int{-1, 1}},
		{"escape after selection", [][]input.Scancode{nil, {input.KeyTab}, {input.KeyEscape}}, []int{-1, -1, 1}},
		{"select and discard", [][]input.Scancode{nil, {input.KeyTab}, {input.KeyEnter}}, []int{-1, -1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ui, in := core.New(nil), &input.State{}
			ui.Theme = theme.Editor()
			choice := -1
			q := context.Question{Title: "Discard?", Message: "History cannot be recovered.",
				Buttons: []string{"Discard", "Cancel"}, SafeChoice: true, Then: func(n int) { choice = n }}
			a := &App{ui: ui, ctx: &context.Editor{}, modals: []modal{{kind: modalAsk, ask: q, focus: true}}}
			for i, keys := range tc.frames {
				in.BeginFrame()
				for _, key := range keys {
					in.ApplyKeyDown(key, 0, 0, false)
				}
				ui.Begin(in, mathx.Vec2{X: 800, Y: 600}, 1)
				a.drawModals()
				ui.End()
				for _, key := range keys {
					in.ApplyKeyUp(key, 0, 0)
				}
				if choice != tc.choices[i] {
					t.Fatalf("frame %d: got %d, want %d", i, choice, tc.choices[i])
				}
			}
			if len(a.modals) != 0 || ui.Focus() != 0 {
				t.Fatal("resolved question retained its modal or keyboard focus")
			}
		})
	}
}

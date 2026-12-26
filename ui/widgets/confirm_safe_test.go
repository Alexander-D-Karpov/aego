package widgets

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/theme"
)

func TestConfirmSafeStartsWarningAtBeginning(t *testing.T) {
	ui := confirmTestContext(mathx.Vec2{X: 310, Y: 180})
	defer ui.End()
	id := core.IDOf("safe-scroll-test")
	ui.OpenModal(id)
	*ui.ModalScroll() = 100 // A preceding question can use the same shell modal ID.
	if result := ConfirmSafe(ui, id, "Discard?", strings.Repeat("important warning ", 100), true, "Discard", "Cancel"); result != -1 {
		t.Fatal("opening confirmation unexpectedly chose an action", result)
	}
	if *ui.ModalScroll() != 0 {
		t.Fatal("new confirmation hid its warning at the preceding scroll position")
	}
	*ui.ModalScroll() = 100
	ConfirmSafe(ui, id, "Discard?", strings.Repeat("important warning ", 100), false, "Discard", "Cancel")
	if *ui.ModalScroll() != 100 {
		t.Fatal("confirmation prevented scrolling after the opening frame")
	}
}

func TestConfirmSafeKeyboardRequiresSelection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		opening  []input.Scancode
		frames   [][]input.Scancode
		expected []int
	}{
		{"opening enter", []input.Scancode{input.KeyEnter}, [][]input.Scancode{{input.KeyEnter}}, []int{-1, 1}},
		{"default enter", nil, [][]input.Scancode{{input.KeyEnter}}, []int{-1, 1}},
		{"escape", nil, [][]input.Scancode{{input.KeyTab}, {input.KeyEscape}}, []int{-1, -1, 1}},
		{"explicit keyboard discard", nil, [][]input.Scancode{{input.KeyTab}, {input.KeyEnter}}, []int{-1, -1, 0}},
		{"navigation and enter together", nil, [][]input.Scancode{{input.KeyTab, input.KeyEnter}, {input.KeyEnter}}, []int{-1, -1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ui, in := core.New(nil), &input.State{}
			ui.Theme = theme.Editor()
			id := core.IDOf("safe-confirm-test")
			frame := func(opening bool, keys []input.Scancode) int {
				in.BeginFrame()
				for _, key := range keys {
					in.ApplyKeyDown(key, 0, 0, false)
				}
				ui.Begin(in, mathx.Vec2{X: 800, Y: 600}, 1)
				ui.OpenModal(id)
				got := ConfirmSafe(ui, id, "Discard?", "Cannot recover this history.", opening, "Discard", "Cancel")
				ui.End()
				for _, key := range keys {
					in.ApplyKeyUp(key, 0, 0)
				}
				return got
			}
			if got := frame(true, tc.opening); got != tc.expected[0] {
				t.Fatalf("opening frame: got %d, want %d", got, tc.expected[0])
			}
			for i, keys := range tc.frames {
				if got := frame(false, keys); got != tc.expected[i+1] {
					t.Fatalf("frame %d: got %d, want %d", i, got, tc.expected[i+1])
				}
			}
		})
	}
}

func TestConfirmKeepsItsExistingDefault(t *testing.T) {
	ui, in := core.New(nil), &input.State{}
	ui.Theme = theme.Editor()
	in.ApplyKeyDown(input.KeyEnter, 0, 0, false)
	ui.Begin(in, mathx.Vec2{X: 800, Y: 600}, 1)
	id := core.IDOf("ordinary-confirm-test")
	ui.OpenModal(id)
	if got := Confirm(ui, id, "Save?", "Choose an action.", "Save", "Cancel"); got != 0 {
		t.Fatalf("ordinary confirmation changed default: got %d", got)
	}
	ui.End()
}

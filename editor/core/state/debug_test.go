package state

import (
	"slices"
	"testing"
)

func TestLocalBreakpoints(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	st := Default()
	st.BreakOnFault = true
	b := Breakpoint{Anchor: [32]byte{1}, Source: [32]byte{2}, File: "scripts/игра/player.aes", Line: 12, Column: 17, Disabled: true, Every: 2, Condition: "x > 2", Log: "x={x}"}
	st.Breakpoints = []Breakpoint{b, {File: "../x.aes", Line: 1}, {File: "scripts/main.aes", Line: -1}}
	if err := Save(first, st); err != nil {
		t.Fatal(err)
	}
	got, err := Load(first)
	if err != nil || !got.BreakOnFault || !slices.Equal(got.Breakpoints, []Breakpoint{b}) {
		t.Fatal(got, err)
	}
	other, err := Load(second)
	if err != nil || other.BreakOnFault || len(other.Breakpoints) != 0 {
		t.Fatal(other, err)
	}
}

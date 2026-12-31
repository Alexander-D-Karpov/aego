package platform

import (
	"strings"
	"testing"

	"go.akarpov.ru/aego/platform/input"
)

func TestTextSubmission(t *testing.T) {
	var s input.State
	a := strings.Repeat("x", 31) + "🙂" + strings.Repeat("я", 45000)
	ApplyInput(&s, Event{Kind: EvTextEditing, Str: "中国", EditStart: 1, EditLen: 1})
	if c := s.Editing(); !c.Updated || c.Text != "中国" || c.Start != 1 || c.Length != 1 || len(s.Text()) != 0 {
		t.Fatal("composition")
	}
	for _, str := range []string{"a", a, a} {
		e := Event{Kind: EvTextInput}
		e.SetText(str)
		ApplyInput(&s, e)
	}
	snap := s.Snapshot()
	if string(s.Text()) != "a"+a+a || s.Editing().Text != "" {
		t.Fatal("submission lost")
	}
	s.BeginFrame()
	if s.Editing().Updated || len(s.Text()) != 0 {
		t.Fatal("frame leak")
	}
	s.Restore(snap)
	var got []string
	s.ForEachCommit(func(x string) { got = append(got, x) })
	if len(got) != 3 || got[0] != "a" || got[1] != a || got[2] != a {
		t.Fatal("operation boundaries")
	}
	s.ApplyText([]byte{0xff})
	s.ApplyText([]byte(a))
	if s.Snapshot() != snap {
		t.Fatal("invalid text or overflow partially applied")
	}
	ApplyInput(&s, Event{Kind: EvWindowFocusLost})
	if s.Editing().Updated || len(s.Text()) > 0 {
		t.Fatal("focus leak")
	}
}

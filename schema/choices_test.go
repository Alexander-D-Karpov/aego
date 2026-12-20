package schema

import "testing"

func TestNamedProjectChoices(t *testing.T) {
	type selected struct {
		Channel string  `aego:"channel"`
		Index   int32   `aego:"index"`
		Gain    float32 `aego:"gain"`
	}
	td, err := Register[selected](NewRegistry(), Name("test.Selected"), ChoicesFrom("channel", "mix", "children"), ChoicesFrom("index", "mix", "children"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"channel", "index"} {
		fd, ok := td.Field(name)
		if !ok || fd.Hints.Choices.Section != "mix" || fd.Hints.Choices.List != "children" {
			t.Fatal(name, fd)
		}
	}
	for _, opt := range []Option{Bitset("channel", "mix", "children"), ChoicesFrom("gain", "mix", "children")} {
		if _, err := Register[selected](NewRegistry(), Name("test.Invalid"), opt); err == nil {
			t.Fatal("invalid hint accepted")
		}
	}
}

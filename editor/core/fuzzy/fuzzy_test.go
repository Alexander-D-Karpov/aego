package fuzzy

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTextOffsets(t *testing.T) {
	var pos []int
	for _, tc := range []struct{ query, label, matched string }{
		{"отладка", "Отладка записанной игры", "Отладка"},
		{"пз", "Поиск записей", "Пз"},
		{"β", "αΒ", "Β"},
		{"уя", "У🦊Я", "УЯ"},
		{"iP", "İn Play", "İP"},
		{"sp", "scriptPanel", "sP"},
		{strings.Repeat("ё", 600), strings.Repeat("Ё", 600), strings.Repeat("Ё", 600)},
	} {
		var ok bool
		_, pos, ok = Match(tc.query, tc.label, pos)
		if !ok {
			t.Fatal(tc.query)
		}
		var b strings.Builder
		for _, off := range pos {
			if !utf8.RuneStart(tc.label[off]) {
				t.Fatalf("%s split at %d", tc.query, off)
			}
			r, _ := utf8.DecodeRuneInString(tc.label[off:])
			b.WriteRune(r)
		}
		if b.String() != tc.matched {
			t.Errorf("%s in %s matched %s", tc.query, tc.label, b.String())
		}
	}
	if _, _, ok := Match("ё", "ю", nil); ok {
		t.Fatal("matched unrelated characters")
	}
}

package widgets

import (
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/render/text"
	"go.akarpov.ru/aego/ui/core"
)

func BenchmarkWrapParagraph(b *testing.B) {
	data, err := os.ReadFile("../../engine/res/fonts/ui-14@1.json")
	if err != nil {
		b.Fatal(err)
	}
	f, err := text.BakedMetrics(data)
	if err != nil {
		b.Fatal(err)
	}
	c := &core.Context{}
	c.SetFont(f)
	s := strings.Repeat("Play recordings keep the scene entry and the input journal. ", 8)
	b.ReportAllocs()
	for b.Loop() {
		walkWrapped(c, s, 420, func(string) {})
	}
}

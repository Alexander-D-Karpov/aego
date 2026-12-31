package shaped

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"testing"

	"go.akarpov.ru/aego/format/fontpack"
	"go.akarpov.ru/aego/gpu/null"
)

func arabic(t *testing.T) *Face {
	t.Helper()
	src, err := os.ReadFile("../../../examples/ui-coop/assets/NotoSansArabic-Regular.ttf")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(src)) != "bdff3e5659d67e67def05b33f749683b9376ae819d65d3dd62ac4640b3aaef48" {
		t.Fatal("reference face changed")
	}
	data, err := fontpack.Encode(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestHarfBuzzArabic(t *testing.T) {
	f := arabic(t)
	var s Shaper
	l, err := s.Layout(Family{f}, Request{Text: "سَلَام", Language: "ar", Size: 32, RTL: true})
	if err != nil {
		t.Fatal(err)
	}
	if l.Width != 59.75 || len(l.Glyphs) != 6 || len(l.Lines) != 1 || l.Missing != 0 {
		t.Fatalf("layout %+v", l)
	}
	ink := 0
	for i, g := range l.Glyphs {
		if g.ID != []uint32{74, 11, 370, 71, 370, 37}[i] || g.Start != []int{5, 4, 2, 2, 0, 0}[i] || g.End <= g.Start || g.End > 6 {
			t.Fatalf("glyph %d: %+v", i, g)
		}
		mask, err := g.Face.Raster(g.ID, 32)
		if err != nil || mask.Image == nil {
			t.Fatalf("outline %d: %v", i, err)
		}
		for _, a := range mask.Image.Pix {
			ink += int(a)
		}
	}
	if ink < 20000 {
		t.Fatal("missing glyph pixels", ink)
	}
	t.Logf("advance=%g glyphs=%v coverage=%d", l.Width, l.Glyphs, ink)
}
func TestExtendedClusters(t *testing.T) {
	runes := []rune("سَá👩‍🚀🇯🇵\r\n")
	if got := Boundaries(runes, nil); !slices.Equal(got, []int{0, 2, 4, 7, 9, 11}) {
		t.Fatal(got)
	}
}
func TestAtlasLifecycle(t *testing.T) {
	dev := null.New()
	before := dev.ResourceStats()
	var atlas Atlas
	atlas.Begin(dev)
	f := arabic(t)
	g := Glyph{ID: 37, Face: f}
	first, err := atlas.Glyph(g, 32)
	if err != nil || first.Region.IsZero() {
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(200, func() {
		got, err := atlas.Glyph(g, 32)
		if err != nil || got != first {
			t.Fatal(got, err)
		}
	}); n != 0 {
		t.Fatalf("warm glyph allocations %v", n)
	}
	if atlas.Uploads != 1 || atlas.Pages() != 1 {
		t.Fatal("unexpected rasterization")
	}
	for j := 0; j < MaxPages-1; j++ {
		page, x, y, err := atlas.place(PageSize, PageSize)
		if err != nil || x != 0 || y != 0 {
			t.Fatal(err)
		}
		page.frame, page.x, page.height = atlas.frame, PageSize, PageSize
	}
	if _, _, _, err := atlas.place(PageSize, PageSize); err == nil {
		t.Fatal("evicted a visible page")
	}
	atlas.Begin(dev)
	if _, _, _, err := atlas.place(PageSize, PageSize); err != nil {
		t.Fatal("page should be reusable", err)
	}
	atlas.Close()
	if dev.ResourceStats() != before {
		t.Fatal("glyph atlas leaked textures")
	}
}

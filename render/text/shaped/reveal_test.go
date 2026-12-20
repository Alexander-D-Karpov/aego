package shaped

import (
	"slices"
	"testing"
)

func TestRevealMergedIntervals(t *testing.T) {
	line := "ffi!é👩‍🚀"
	layout := &Layout{Glyphs: []Glyph{{Start: 5, End: 6}, {Start: 1, End: 3}, {Start: 0, End: 2}}}
	got := RevealEnds(line, layout)
	if !slices.Equal(got, []int{0, 3, 3, 3, 4, 6, 9}) {
		t.Fatal(got)
	}
	if !slices.Equal(RevealEnds("", nil), []int{0}) {
		t.Fatal("empty")
	}
}

func TestRevealAfterShaping(t *testing.T) {
	family := Family{stationFace(t, "StationSans.ttf"), arabic(t), stationFace(t, "StationCJK.otf")}
	var s Shaper
	for _, width := range []float32{89, 137, 395} {
		for _, line := range []string{"سَلَام (A12) نور\nfi", "中文。你好 \n選択 👩‍🚀", "е́ é École • ffi"} {
			layout, err := s.Layout(family, Request{Text: line, Width: width, Size: 23, RTL: true})
			if err != nil {
				t.Fatal(err)
			}
			orig := slices.Clone(layout.Glyphs)
			stops := RevealEnds(line, &layout)
			cluster := Boundaries([]rune(line), nil)
			if len(stops) != len(cluster) || !slices.IsSorted(stops) || stops[len(stops)-1] != len([]rune(line)) {
				t.Fatal(stops)
			}
			for i, limit := range stops {
				if !slices.Contains(cluster, limit) || limit < cluster[i] {
					t.Fatal(i, limit, cluster)
				}
				for _, g := range layout.Glyphs {
					if g.Start < limit && limit < g.End {
						t.Fatal("split glyph", i, g)
					}
				}
			}
			if !slices.Equal(orig, layout.Glyphs) {
				t.Fatal("layout moved")
			}
		}
	}
}

package run

import (
	"image"
	"image/color"
	"testing"
)

func TestGoldenRegions(t *testing.T) {
	a, b := image.NewRGBA(image.Rect(0, 0, 100, 100)), image.NewRGBA(image.Rect(0, 0, 100, 100))
	g := GoldenRule{Mask: &PixelRegion{2, 3, 10, 10}, Critical: &PixelRegion{40, 40, 3, 3}, ChangedPPM: 102, Channel: 10, Reason: "Ignore blinking caret and allow a single antialiased edge pixel"}
	a.SetRGBA(11, 12, color.RGBA{R: 40})
	a.SetRGBA(12, 12, color.RGBA{R: 40})
	a.SetRGBA(22, 12, color.RGBA{R: 10})
	var r GoldenResult
	if diff, err := g.compare(&r, a, b); err != nil || diff != nil || r.Changed != 1 || r.Ignored != 100 || r.Compared != 9900 {
		t.Fatal(r, err)
	}
	a.SetRGBA(40, 40, color.RGBA{R: 1})
	r = GoldenResult{}
	if diff, err := g.compare(&r, a, b); err == nil || r.Critical != 1 || diff.RGBAAt(40, 40).R != 255 || diff.RGBAAt(11, 12).A != 0 {
		t.Fatal("lost critical pixel", r, err)
	}
	for _, bad := range []GoldenRule{
		{Mask: &PixelRegion{0, 0, 1, 1}},
		{Mask: &PixelRegion{20, 20, 50, 50}, Reason: "too wide"},
		{Mask: g.Critical, Critical: g.Critical, Reason: "overlap"},
		{Region: &PixelRegion{0, 0, 101, 1}, Reason: "outside"},
		{Region: &PixelRegion{1, 1, 2, 2}, Critical: g.Critical, Reason: "misses a control"},
		{ChangedPPM: 1}, {Channel: 255, Reason: "all"},
	} {
		if _, _, _, err := bad.validate(a.Bounds()); err == nil {
			t.Fatal(bad)
		}
	}
}

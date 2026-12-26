//go:build aego_editor && aego_gltest && linux && cgo && !aego_nonative

package docsview

import (
	"encoding/json"
	"image"
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/playground"
)

// Compare only the pixels inside the shared Game View. Reversing chunk order must leave the contour unchanged while moving the sampled origin must change it.
func TestNoiseGuideGameViews(t *testing.T) {
	p, err := playground.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, settings string
		same         bool
	}{
		{"field", "UseProfile=true", false}, {"field", "Volume=true SliceZ=0.75", false},
		{"field", "FBM=true", false}, {"field", "FBM=true Octaves=1", true},
		{"field", "FBM=true Gain=0", true}, {"field", "UnitRange=true", false},
		{"field", "Volume=true FBM=true Lacunarity=1.5", false},
		{"chunks", "Reverse=true", true}, {"chunks", "Origin=-12", false}, {"chunks", "ShowWhole=true", false}, {"biomes", "Water=0.7", false},
	} {
		t.Run(tc.id+"/"+tc.settings, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			entry, ok := p.Docs().Get("noise/" + tc.id)
			if !ok || entry.Try == "" {
				t.Fatal("missing guide")
			}
			code, err := p.TryCode(entry.TryScript)
			if err != nil {
				t.Fatal(err)
			}
			a, err := New(Options{Width: 960, Height: 440})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			a.e.SetLockstep(true)
			capture := func(sceneText string) []uint32 {
				t.Helper()
				req, err := json.Marshal(map[string]any{"scene": sceneText, "select": entry.TrySelect, "code": code, "artifacts": entry.TryArtifacts})
				if err != nil {
					t.Fatal(err)
				}
				if reply := a.Call("load", req); reply.Error != "" {
					t.Fatal(reply.Error)
				}
				if err := a.Step(10); err != nil {
					t.Fatal(err)
				}
				if msgs := errorsOf(a); len(msgs) > 0 {
					t.Fatal(msgs)
				}
				var shot *image.RGBA
				var captureErr error
				a.e.CaptureFrame(func(img *image.RGBA, err error) { shot, captureErr = img, err })
				if err := a.Step(1); err != nil || captureErr != nil || shot == nil {
					t.Fatalf("capture: %v %v", err, captureErr)
				}
				area, err := a.viewport.pixelRect(shot.Bounds().Dx(), shot.Bounds().Dy())
				if err != nil {
					t.Fatal(err)
				}
				pixels := make([]uint32, 0, area.Dx()*area.Dy())
				counts := map[uint32]int{}
				for y := area.Min.Y; y < area.Max.Y; y++ {
					for x := area.Min.X; x < area.Max.X; x++ {
						c := shot.RGBAAt(x, y)
						value := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
						pixels = append(pixels, value)
						counts[value]++
					}
				}
				maxCount := 0
				for _, count := range counts {
					maxCount = max(maxCount, count)
				}
				if len(pixels)-maxCount < 100 {
					t.Fatal("empty Game View")
				}
				return pixels
			}
			base := capture(entry.Try)
			changed := capture(strings.Replace(entry.Try, "enabled=true {", "enabled=true { "+tc.settings+" ", 1))
			n := 0
			for i := range base {
				if base[i] != changed[i] {
					n++
				}
			}
			if (tc.same && n != 0) || (!tc.same && n < 100) {
				t.Fatalf("%d changed pixels", n)
			}
		})
	}
}

package editor

import (
	"testing"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/modules/audio/core/edit"
)

func TestMusicRulerAndSnapUseSameSourceBeats(t *testing.T) {
	d := audioedit.Document{Source: audioedit.Source{Frames: 48000 * 120, SampleRate: 48000}, BPM: 120, Downbeat: 48000, BeatsPerBar: 4}
	c := clipEdit{snapGrid: true}
	labels := []string{"0.3", "0.4", "1.1", "1.2", "1.3", "1.4", "2.1"}
	count := 0
	eachVisibleBeat(d, 0, 48000*7/2, mathx.Rect{X: 20, W: 700}, func(n int64, x float32) {
		if count >= len(labels) || beatLabel(n, 4) != labels[count] || x != float32(20+count*100) {
			t.Fatal(count, n, x)
		}
		frame := int64(count * 24000)
		if got := c.snap(ClipView{montage: &d}, frame+5); got != frame {
			t.Fatal("grid snap", got, frame)
		}
		count++
	})
	if count != len(labels) {
		t.Fatal(count)
	}
	eachVisibleBeat(d, 0, 48000*120, mathx.Rect{W: 300}, func(n int64, x float32) {
		if n%4 != 0 || x < 0 || x >= 300 {
			t.Fatal("zoom out must preserve whole bars", n, x)
		}
	})
}

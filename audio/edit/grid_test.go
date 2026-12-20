package audioedit

import (
	"math"
	"strings"
	"testing"
)

func TestMusicalGridAndNonDestructiveSplit(t *testing.T) {
	d, err := New(Source{AssetID: "clip", SHA256: strings.Repeat("0", 64), Frames: 48000 * 600, SampleRate: 48000, Channels: 2})
	if err != nil {
		t.Fatal(err)
	}
	d.BPM = 117.7
	d.Downbeat = 70001
	d.BeatsPerBar = 5
	for n := int64(-2); n < 1000; n++ {
		f, ok := d.BeatFrame(n)
		if !ok || f != d.Downbeat+int64(math.Round(float64(n)*60*48000/117.7)) {
			t.Fatal(n, f)
		}
		i, nearest, ok := d.NearestBeat(f + 800)
		if !ok || i != n || nearest != f {
			t.Fatal(n, f, i, nearest)
		}
	}
	if err = Split(&d, 96000, "B"); err != nil {
		t.Fatal(err)
	}
	if err = Split(&d, 48000, "A"); err != nil {
		t.Fatal(err)
	}
	if d.SectionAt(48000) != (Range{48000, 96000}) || d.SectionAt(96000).Start != 96000 {
		t.Fatal("wrong section")
	}
	if TrimChecked(&d, Range{50000, 120000}) == nil || len(d.Markers) != 2 || d.Trim.Start != 0 {
		t.Fatal("lost section")
	}
	if err = TrimChecked(&d, Range{24000, 120000}); err != nil {
		t.Fatal(err)
	}
	raw, err := d.Encode()
	if err != nil {
		t.Fatal(err)
	}
	copy, err := Decode(raw)
	if err != nil || copy.BPM != d.BPM || copy.Downbeat != d.Downbeat || copy.Meter() != 5 || copy.SectionAt(49000) != d.SectionAt(49000) {
		t.Fatal(err)
	}
}

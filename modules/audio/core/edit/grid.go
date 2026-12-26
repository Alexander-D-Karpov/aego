package audioedit

import (
	"errors"
	"math"
	"strconv"
)

// BeatFrame rounds once from the first downbeat, independent of zoom and previous beats.
func (d Document) BeatFrame(n int64) (int64, bool) {
	if d.BPM <= 0 || d.BPM > 999 || d.Source.SampleRate <= 0 {
		return 0, false
	}
	f := float64(d.Downbeat)
	if n != 0 {
		f += math.Round(float64(n) * float64(d.Source.SampleRate) * 60 / d.BPM)
	}
	if !(f >= 0 && f < float64(d.Source.Frames)) {
		return 0, false
	}
	return int64(f), true
}

func (d Document) NearestBeat(frame int64) (int64, int64, bool) {
	if d.BPM <= 0 || frame < 0 || frame >= d.Source.Frames || d.Source.SampleRate <= 0 {
		return 0, 0, false
	}
	n := int64(math.Round(float64(frame-d.Downbeat) * d.BPM / (float64(d.Source.SampleRate) * 60)))
	f, ok := d.BeatFrame(n)
	return n, f, ok
}

func (d Document) Meter() int {
	if d.BeatsPerBar > 0 {
		return d.BeatsPerBar
	}
	return 4
}

// TrimChecked preserves source-relative coordinates and refuses to erase markers or playback ranges.
func TrimChecked(d *Document, r Range) error {
	if !r.Valid(d.Source.Frames) {
		return errors.New("empty or invalid trim")
	}
	for _, m := range d.Markers {
		if m.Frame < r.Start || m.Frame > r.End {
			return errors.New("trim would remove marker " + m.Label)
		}
	}
	for _, v := range []*Range{d.Intro, d.Loop} {
		if v != nil && (v.Start < r.Start || v.End > r.End) {
			return errors.New("trim would cut a loop or intro")
		}
	}
	SetTrim(d, r)
	return nil
}

// Split places a section boundary without changing the samples on either side.
func Split(d *Document, at int64, label string) error {
	if at <= d.Trim.Start || at >= d.Trim.End {
		return errors.New("split must be inside the clip")
	}
	for _, m := range d.Markers {
		if m.Section && m.Frame == at {
			return errors.New("section already starts here")
		}
	}
	AddMarker(d, Marker{ID: "section-" + strconv.FormatInt(at, 10), Frame: at, Section: true, Label: label})
	return nil
}

func (d Document) SectionAt(frame int64) Range {
	r := d.Trim
	for _, m := range d.Markers {
		if m.Section {
			if m.Frame <= frame {
				r.Start = max(r.Start, m.Frame)
			} else {
				r.End = min(r.End, m.Frame)
			}
		}
	}
	return r
}

package captions

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"

	m "go.akarpov.ru/aego/core/mediatime"
)

func TestSubtitleChanges(t *testing.T) {
	cues := []Cue{
		{ID: "a", Start: m.Second, End: 3 * m.Second, Key: "heard"},
		{ID: "b", Start: 2 * m.Second, End: 4 * m.Second, Key: "bell", Sound: true, Region: "top"},
	}
	orig, err := Prepare(cues)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := orig.Shift([]string{"a", "b"}, -m.Second)
	if err != nil {
		t.Fatal(err)
	}
	split, err := edited.Split("a", "a-2", m.Second)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := split.Find("a")
	b, _ := split.Find("a-2")
	if !a.Active(0) || !a.Active(m.Second-1) || a.Active(m.Second) || !b.Active(m.Second) || b.Active(2*m.Second) {
		t.Fatal(a, b)
	}
	joined, err := split.Join("a", "a-2", "", "")
	if err != nil || !slices.Equal(joined.Cues(), edited.Cues()) {
		t.Fatal(err)
	}
	b.Key = "other"
	change, err := split.Replace(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = change.Join("a", "a-2", "", ""); err == nil {
		t.Fatal("silently dropped different text")
	}
	if _, err = change.Join("a", "a-2", "whole", ""); err != nil {
		t.Fatal(err)
	}
	if _, err = change.Split("a", "a-2", 12); err == nil {
		t.Fatal("duplicate ID")
	}
	for _, pair := range [][]string{{"a", "a"}, {"a", "missing"}, {"a", "b"}} {
		if _, err := orig.Shift(pair, -2*m.Second); err == nil {
			t.Fatal(pair)
		}
	}
	if _, err := orig.Shift([]string{"a"}, math.MaxInt64); err == nil {
		t.Fatal("overflow")
	}
	if !slices.Equal(cues, orig.Cues()) {
		t.Fatal("edit mutated previous track")
	}
}

func TestLongExchange(t *testing.T) {
	at := m.Second*3661 + 123*m.Millisecond
	one := Cue{ID: "Mira-02", Text: "北门\nПринято & understood", Speaker: "Mira & Co", Start: at + m.Millisecond/2 - 1, End: at + m.Second + m.Millisecond/2, Priority: 2, Key: "alarm", Style: "loud", Region: "bottom", Sound: true, Clip: "take-1"}
	two := Cue{ID: "door", Text: "[door]", Start: at + 2*m.Second, End: at + 4*m.Second}
	tr, err := Prepare([]Cue{two, one})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []Format{WebVTT, SubRip} {
		ex, err := tr.Export(f)
		if err != nil {
			t.Fatal(err)
		}
		want := "01:01:01.123 --> 01:01:02.124"
		if f == SubRip {
			want = strings.ReplaceAll(want, ".", ",")
		}
		if !bytes.Contains(ex.Data, []byte(want)) || len(ex.Losses) != 1 || !strings.Contains(ex.Losses[0], "style, region") || strings.Contains(ex.Losses[0], "speaker") != (f == SubRip) {
			t.Fatal(f, ex.Losses, string(ex.Data))
		}
		for _, eol := range []string{"\n", "\r\n", "\r"} {
			data := "\ufeff" + strings.ReplaceAll(string(ex.Data), "\n", eol)
			read, err := Import([]byte(data), f, ex.IDs)
			if err != nil {
				t.Fatal(err)
			}
			a, ok := read.Find(one.ID)
			if !ok || a.Text != one.Text || a.Start != at || a.End != at+m.Second+m.Millisecond || a.Speaker != map[Format]string{WebVTT: one.Speaker}[f] {
				t.Fatal(f, a)
			}
			b, ok := read.Find(two.ID)
			if !ok || b != two {
				t.Fatal(f, b)
			}
			again, err := read.Export(f)
			if err != nil || !bytes.Equal(ex.Data, again.Data) || len(again.Losses) > 0 {
				t.Fatal(err, again.Losses)
			}
		}
	}
}

func TestPlainTextOnly(t *testing.T) {
	raw := "WEBVTT\n\n00:01.200 --> 00:01.500\n&lt;script&gt; &amp;lt;"
	tr, err := Import([]byte(raw), WebVTT, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := tr.Cues()[0].Text; got != "<script> &lt;" {
		t.Fatal(got)
	}
	out, err := tr.Export(WebVTT)
	if err != nil || bytes.Contains(out.Data, []byte("<script>")) {
		t.Fatal(err, string(out.Data))
	}
	if _, err := tr.Export(SubRip); err == nil {
		t.Fatal("SRT markup accepted")
	}
	for _, bad := range []string{
		"00:01.201 --> 00:01.201\na", "00:60.000 --> 02:00.000\nx", "00:01,000 --> 00:02,000\na",
		"00:01.000 --> 00:02.000\n<v Mira><b>tag</b></v>", "00:01.000 --> 00:02.000\n<script>alert(1)</script>",
		"00:01.000 --> 00:02.000\n&unknown;", "00:01.000 --> 00:02.000 region:a\nx", "STYLE\nx",
		"123456789123:00:00.100 --> 123456789123:00:00.500\na", "00:01.000 --> 00:02.000\n\xff",
		"00:01.000 --> 00:02.000\n" + strings.Repeat("a", MaxText+1),
	} {
		if _, err := Import([]byte("WEBVTT\n\n"+bad), WebVTT, nil); err == nil {
			t.Errorf("accepted %.64q", bad)
		}
	}
	srt := "1\n00:00:01,100 --> 00:00:02,000\nA\n"
	if _, err := Import([]byte(srt), SubRip, []string{"a", "b"}); err == nil {
		t.Fatal("extra ID")
	}
	if _, err := Import([]byte(strings.ReplaceAll(srt, ",", ".")), SubRip, nil); err == nil {
		t.Fatal("invalid decimal")
	}
	short, _ := Prepare([]Cue{{ID: "a", End: 1, Text: "A"}})
	if _, err := short.Export(WebVTT); err == nil {
		t.Fatal("zero duration after rounding")
	}
}

func FuzzExchange(f *testing.F) {
	f.Add("WEBVTT\n\n00:10.100 --> 00:10.999\n<v Voice>OK</v>")
	f.Add("1\n10:01:01,000 --> 10:02:02,000\nYes")
	f.Fuzz(func(t *testing.T, s string) {
		for _, format := range []Format{WebVTT, SubRip} {
			tr, err := Import([]byte(s), format, nil)
			if err != nil {
				continue
			}
			ex, err := tr.Export(format)
			if err != nil {
				continue
			}
			back, err := Import(ex.Data, format, ex.IDs)
			if err != nil || !slices.Equal(tr.Cues(), back.Cues()) {
				t.Fatal(err)
			}
		}
	})
}

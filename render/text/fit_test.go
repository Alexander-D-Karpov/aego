package text

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func bakedFont(tb testing.TB, name string) *Font {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join("../../engine/res/fonts", name+".json"))
	if err != nil {
		tb.Fatal(err)
	}
	f, err := BakedMetrics(data)
	if err != nil {
		tb.Fatal(err)
	}
	return f
}

func TestDenseBlocksMatchTheBakedFile(t *testing.T) {
	for _, name := range []string{"ui-14@1", "ui-14@2", "ui-mono-14@1"} {
		data, err := os.ReadFile(filepath.Join("../../engine/res/fonts", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var file fontFileJSON
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		kern := map[[2]rune]float32{}
		for _, k := range file.Kerning {
			if k.Right == "" {
				kern[[2]rune{rune(k.A), rune(k.B)}] = k.K
			}
			for _, b := range k.Right {
				kern[[2]rune{rune(k.A), b}] = k.K
			}
		}
		f := bakedFont(t, name)
		dense := 0
		for _, a := range file.Glyphs {
			if g, ok := f.Glyph(rune(a.C)); !ok || g.Advance != a.Advance || f.Advance(rune(a.C)) != a.Advance {
				t.Fatalf("%s: advance of %q is %v, the file has %v", name, rune(a.C), f.Advance(rune(a.C)), a.Advance)
			}
			for _, b := range file.Glyphs {
				if got, want := f.Kern(rune(a.C), rune(b.C)), kern[[2]rune{rune(a.C), rune(b.C)}]; got != want {
					t.Fatalf("%s: kerning of %q %q is %v, the file has %v", name, rune(a.C), rune(b.C), got, want)
				} else if want != 0 && f.blockOf(rune(a.C)) != nil && a.C>>7 == b.C>>7 {
					dense++
				}
			}
		}
		if len(kern) > 0 && dense == 0 {
			t.Fatalf("%s: no pair is read without the map", name)
		}
	}
}

func TestKerningCanBeReplacedAndCleared(t *testing.T) {
	f := NewFont(10, 1, 12, 9)
	for _, p := range [][2]rune{{'A', 'V'}, {'Г', 'а'}, {'A', 'а'}, {'é', 'è'}, {-1, 'A'}, {'A', -1}} {
		if f.Kern(p[0], p[1]) != 0 {
			t.Fatalf("%q has kerning in an empty font", p)
		}
		for _, k := range []float32{0, -2, 1.5, 0} {
			f.SetKern(p[0], p[1], k)
			if got := f.Kern(p[0], p[1]); got != k {
				t.Fatalf("%q: got %v, want %v", p, got, k)
			}
		}
	}
}

// fitByMeasuring measures every candidate from the start of s.
func fitByMeasuring(f *Font, s string, width float32) int {
	if f.Measure(s).X <= width {
		return len(s)
	}
	cut := 0
	for i := range len(s) {
		if s[i] != ' ' {
			continue
		}
		if f.Measure(s[:i]).X > width {
			break
		}
		cut = i
	}
	if cut > 0 {
		return cut
	}
	for start := 0; start < len(s); {
		_, size := utf8.DecodeRuneInString(s[start:])
		if end := start + size; f.Measure(s[:end]).X > width {
			if start == 0 {
				return end
			}
			return start
		}
		start += size
	}
	return len(s)
}

func TestFitLineMatchesMeasuringEveryPrefix(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	tight := bakedFont(t, "ui-14@1")
	// Kerning wider than the advance makes a line shorter as it grows.
	for _, c := range "abcdeАБВГ " {
		tight.SetKern('a', c, -9)
	}
	fonts := []*Font{bakedFont(t, "ui-14@1"), bakedFont(t, "ui-20@2"), bakedFont(t, "ui-mono-12@1"), tight, NewFont(10, 1, 12, 9)}
	alphabet := []string{"a", "V", "A", "w", ".", " ", " ", " ", "\t", "Г", "а", "ж", "é", "…", "漢", "👍", "\xff", "\r", "W"}
	for n := range 60000 {
		var b strings.Builder
		for range r.IntN(40) {
			b.WriteString(alphabet[r.IntN(len(alphabet))])
		}
		s, f := b.String(), fonts[n%len(fonts)]
		width := r.Float32() * 320
		switch r.IntN(40) {
		case 0:
			width = 0
		case 1:
			width = -5
		case 2:
			width = float32(math.NaN())
		case 3:
			width = f.Measure(s).X
		case 4, 5, 6, 7, 8:
			if runes := []rune(s); len(runes) > 0 {
				width = f.Measure(string(runes[:r.IntN(len(runes))])).X
			}
		}
		if got, want := f.FitLine(s, width), fitByMeasuring(f, s, width); got != want {
			t.Fatalf("%q in %v: %d bytes, measuring every prefix gives %d", s, width, got, want)
		}
	}
	s := strings.Repeat("Проверка line fitting ", 20)
	if n := testing.AllocsPerRun(20, func() { fonts[0].FitLine(s, 200) }); n != 0 {
		t.Fatalf("FitLine allocates %v", n)
	}
}

func BenchmarkMeasure(b *testing.B) {
	f := bakedFont(b, "ui-14@1")
	for _, bc := range []struct{ name, text string }{
		{"Latin", "Create an empty project or open a recent one to get started."},
		{"Cyrillic", "Создайте пустой проект или откройте один из недавних проектов."},
	} {
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				f.Measure(bc.text)
			}
		})
	}
}

package shaped

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"go.akarpov.ru/aego/format/fontpack"
)

func stationFace(t *testing.T, name string) *Face {
	t.Helper()
	b, err := os.ReadFile("../../../examples/ui-coop/assets/" + name)
	if err != nil {
		t.Fatal(err)
	}
	data, err := fontpack.Encode(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	face, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	return face
}

func TestPortableTextAndBreaks(t *testing.T) {
	family := Family{stationFace(t, "StationSans.ttf"), arabic(t), stationFace(t, "StationCJK.otf")}
	var sh Shaper
	digest := sha256.New()
	for _, item := range []struct {
		lang, text string
		rtl        bool
	}{
		{"ru", "Радиостанция · е́ é École", false},
		{"zh-Hans", "你好世界，中文。中国「你好」", false},
		{"ja", "日本語「東京駅」ゲーム、設定。", false},
		{"ko", "안녕하세요 세계 한국어 설정", false},
		{"ar", "سَلَام (A12) نور", true},
	} {
		l, err := sh.Layout(family, Request{Text: item.text, Language: item.lang, RTL: item.rtl, Size: 24, Width: 115})
		if err != nil || l.Missing != 0 || len(l.Lines) < 2 {
			t.Fatalf("%s %v missing=%d lines=%d", item.lang, err, l.Missing, len(l.Lines))
		}
		runes := []rune(item.text)
		bounds := Boundaries(runes, nil)
		for _, ln := range l.Lines {
			line := l.Glyphs[ln.First : ln.First+ln.Count]
			if !item.rtl && (strings.ContainsRune("，。、」", runes[line[0].Start]) || runes[line[len(line)-1].Start] == '「') {
				t.Fatalf("illegal break for %s: %v", item.lang, line)
			}
			fmt.Fprintf(digest, "%d,%g,%g,%g;", ln.Count, ln.Width, ln.Height, ln.Baseline)
			for _, g := range line {
				if g.ID == 0 || g.End > len(runes) || g.Start < 0 || g.End <= g.Start {
					t.Fatal("bad source", g)
				}
				if _, err := g.Face.Raster(g.ID, 24); err != nil {
					t.Fatal(item.lang, g.ID, err)
				}
				fmt.Fprintf(digest, "%d,%d,%d,%g,%g,%g;", g.ID, g.Start, g.End, g.X, g.Y, g.Advance)
			}
		}
		seen := map[int]bool{}
		for _, cell := range l.Cells(item.text, "start") {
			if !slices.Contains(bounds, cell.Left) || !slices.Contains(bounds, cell.Right) || cell.End < cell.X {
				t.Fatal("split grapheme", item.lang, cell)
			}
			seen[cell.Left], seen[cell.Right] = true, true
		}
		for _, edge := range bounds {
			if !seen[edge] {
				t.Fatalf("caret %d missing %s", edge, item.lang)
			}
		}
	}
	got := fmt.Sprintf("%x", digest.Sum(nil))
	if got != "4b3833140f827c782540237a12b7b8630092b94970f74239721baec60b3cf7bb" {
		t.Fatalf("positioned glyphs %s", got)
	}
	t.Log("positioned glyphs", got)
}

func TestVisualOrderAndWholeReplacement(t *testing.T) {
	family := Family{stationFace(t, "StationSans.ttf"), arabic(t)}
	var sh Shaper
	text := "سَلَام (A12) نور"
	l, err := sh.Layout(family, Request{Text: text, RTL: true, Language: "ar", Size: 32})
	if err != nil || l.Missing != 0 {
		t.Fatal(err, l.Missing)
	}
	var order strings.Builder
	for _, c := range l.Cells(text, "start") {
		order.WriteString(string([]rune(text)[min(c.Left, c.Right):max(c.Left, c.Right)]))
	}
	if !strings.Contains(order.String(), "A12") || !strings.HasPrefix(order.String(), "رون") || !strings.HasSuffix(order.String(), "سَ") {
		t.Fatal(order.String())
	}
	for _, txt := range []string{"👩🏿‍🚀", "👨‍👩‍👧‍👦", "🇯🇵"} {
		l, err = sh.Layout(family, Request{Text: "A" + txt + "B", Size: 24})
		if err != nil || l.Missing != 1 || len(l.Glyphs) != 3 || l.Glyphs[1].ID == 0 || l.Glyphs[1].Start != 1 || l.Glyphs[1].End != 1+len([]rune(txt)) {
			t.Fatal(txt, err, l)
		}
	}
}

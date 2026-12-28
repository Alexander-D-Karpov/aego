package aetext

import "testing"

func TestSourceSpans(t *testing.T) {
	raw := "// заголовок\r\nproject version=1 { a = [\"//\", {s=2}] // x\r\n b=asset (\"идея\") part \"π\" rev=3 { url=\"https://x\" } }"
	n, s, err := ParseSource([]byte(raw), "test", Limits{MaxDepth: 8, MaxItems: 25})
	if err != nil {
		t.Fatal(err)
	}
	for pos, want := range map[Pos]string{n.Fields[0].Pos: `["//", {s=2}]`, n.Fields[1].Pos: `asset ("идея")`, n.Blocks[0].Pos: `{ url="https://x" }`, n.Blocks[0].Fields[0].Pos: `"https://x"`} {
		got := s[pos]
		if text := raw[got.Body:got.End]; text != want {
			t.Errorf("source %s wanted %s", text, want)
		}
	}
}

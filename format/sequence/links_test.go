package sequence

import (
	"fmt"
	"strings"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	media "go.akarpov.ru/aego/core/mediatime"
)

type bank map[ids.AssetID][]byte

func (b bank) Sequence(id ids.AssetID) ([]byte, bool) { v, ok := b[id]; return v, ok }
func TestNestedAssets(t *testing.T) {
	nested := func(i uint64) *Program {
		t.Helper()
		p, err := Compile(Score{Duration: sec, Rate: media.Rate{Num: 60, Den: 1}, Iterations: 1,
			Roles: []Role{{ID: "sub", Kind: "sequence"}}, Tracks: []Track{{ID: "track", Role: "sub", Kind: "nested", Property: "run",
				Clips: []Clip{{ID: "fragment", Window: Window{End: sec, Speed: media.Rate{Num: 1, Den: 1}}, Asset: ids.AssetID{Lo: i}}}}}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	b := bank{}
	id := ids.AssetID{Lo: 1}
	p := nested(2)
	if p.CheckAssets(id, b, nil) == nil {
		t.Fatal("missing asset")
	}
	b[ids.AssetID{Lo: 2}] = nested(1).Binary()
	if err := p.CheckAssets(id, b, nil); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatal(err)
	}
	for i := uint64(2); i <= MaxDepth; i++ {
		b[ids.AssetID{Lo: i}] = nested(i + 1).Binary()
	}
	b[ids.AssetID{Lo: MaxDepth + 1}] = airlock(t).Binary()
	if err := p.CheckAssets(id, b, nil); err == nil || !strings.Contains(err.Error(), "nesting") {
		t.Fatal(err)
	}
	b[ids.AssetID{Lo: MaxDepth}] = airlock(t).Binary()
	if err := p.CheckAssets(id, b, nil); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckAssets(id, b, func(kind string, id ids.AssetID) error {
		if kind == "animClip" {
			return fmt.Errorf("bad animation")
		}
		return nil
	}); err == nil || !strings.Contains(err.Error(), "bad animation") {
		t.Fatal(err)
	}
}

package animation

import (
	"math"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/animation/anim"
)

func TestPortraitSampling(t *testing.T) {
	a, b := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}
	c := &anim.Clip{Length: 2, Loop: anim.LoopRepeat, Events: []anim.Event{{Name: "unlock", T: 1}}, Tracks: []anim.Track{
		{Target: "door", Property: anim.SpriteProp, Kind: schema.KindAssetRef, Keys: []anim.Key{{V: anim.Asset(b)}}},
		{Property: anim.SpriteProp, Kind: schema.KindAssetRef, Keys: []anim.Key{{V: anim.Asset(a)}, {T: 1.75, V: anim.Asset(b)}}},
	}}
	for _, tc := range []struct {
		seconds float64
		want    ids.AssetID
	}{
		{1.75, b}, {1.5, a}, {2, a}, {5.875, b}, {0, a}, {-1, ids.AssetID{}}, {math.NaN(), ids.AssetID{}},
	} {
		got, ok := rootSprite(c, tc.seconds)
		if got != tc.want || ok == tc.want.IsZero() {
			t.Fatalf("%v got %v", tc, got)
		}
	}
	c.Tracks = c.Tracks[:1]
	if _, ok := rootSprite(c, 0); ok {
		t.Fatal("took child sprite")
	}
}

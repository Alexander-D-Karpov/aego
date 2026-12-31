package narrative

import (
	"fmt"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/dialogue"
)

func TestValidatePortraitKinds(t *testing.T) {
	for _, tc := range []struct {
		sprite, anim ids.AssetID
		ok           bool
	}{
		{asset.BuiltinRunner(1), asset.BuiltinRunClip, true},
		{asset.BuiltinRunner(1), asset.BuiltinRunner(1), false},
		{asset.BuiltinCube, asset.BuiltinRunClip, false},
		{ids.AssetID{Lo: 42}, asset.BuiltinRunClip, false},
	} {
		text := fmt.Sprintf(`dialogue version=1{
 speakers=[{id="player" name="cast.player" portraits=[{emotion="neutral" sprite=asset("%s") clip=asset("%s")}]}]
 entry id="start"{name="start" next={id="finish" to="out"}}
 end id="out"{result="stop"}
 }`, tc.sprite.String(), tc.anim.String())
		d, err := dialogue.Parse([]byte(text), "role")
		if err != nil {
			t.Fatal(err)
		}
		if err = checkPresentationAssets(d.Graph(), nil); (err == nil) != tc.ok {
			t.Error(tc, err)
		}
	}
}

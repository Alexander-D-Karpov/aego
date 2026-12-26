package render2d

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/cinematic"
	"go.akarpov.ru/aego/scene"
)

func (ls *lightingState) presented(h scene.NodeHandle, original *SpriteRenderer, copyTo *SpriteRenderer) *SpriteRenderer {
	if ls == nil || ls.film == nil {
		return original
	}
	b, ok := ls.film.Sprite(h)
	if !ok {
		return original
	}
	if b.Visible == cinematic.Off {
		return nil
	}
	*copyTo = *original
	if !b.Frame.IsZero() && b.Frame != original.Sprite.ID {
		copyTo.Sprite = asset.NewRef[asset.Texture](b.Frame)
	}
	copyTo.FlipX = b.FlipX.Apply(original.FlipX)
	copyTo.FlipY = b.FlipY.Apply(original.FlipY)
	copyTo.Tint = b.Tint(original.Tint)
	copyTo.Size = b.Size(original.Size)
	return copyTo
}

func cameraEnabled(shots []cinematic.Shot, h scene.NodeHandle, on bool) bool {
	for _, b := range shots {
		if b.Node == h && b.Weight >= .5 {
			on = b.Active.Apply(on)
		}
	}
	return on
}

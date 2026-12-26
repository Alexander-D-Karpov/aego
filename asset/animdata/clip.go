// Package animdata shares prepared animation clips between players and timeline previews.
package animdata

import (
	"errors"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/animation/anim"
)

var errNoClip = errors.New("the clip is not loaded")

// Clip returns the resolver's immutable clip. Samplers and event cursors belong to callers.
func Clip(res asset.Resolver, id ids.AssetID) *anim.Clip {
	if res == nil || id.IsZero() {
		return nil
	}
	dec, ok := res.(asset.Decoder)
	src, ok2 := res.(asset.AnimSource)
	if !ok || !ok2 {
		return nil
	}
	v, err := dec.Decoded(id, "anim.clip", func() (any, error) {
		data, ok := src.Anim(id)
		if !ok {
			return nil, errNoClip
		}
		c, err := anim.Unmarshal(data)
		if err != nil {
			return nil, err
		}
		return c, nil
	})
	if err != nil {
		return nil
	}
	c, _ := v.(*anim.Clip)
	return c
}

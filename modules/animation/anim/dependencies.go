package anim

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/schema"
)

// Dependencies returns the referenced assets in canonical order.
func (c *Clip) Dependencies(self ids.AssetID) []ids.AssetID {
	var out []ids.AssetID
	for i := range c.Tracks {
		t := &c.Tracks[i]
		if t.Kind != schema.KindAssetRef {
			continue
		}
		for _, k := range t.Keys {
			if id := k.V.A; !id.IsZero() && id != self && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	slices.SortFunc(out, func(a, b ids.AssetID) int { return strings.Compare(a.String(), b.String()) })
	return out
}

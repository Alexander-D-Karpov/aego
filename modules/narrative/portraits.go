package narrative

import (
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/dialogue"
)

func checkPresentationAssets(g *dialogue.Graph, data any) error {
	var idx *asset.Index
	if src, ok := data.(interface{ Index() *asset.Index }); ok {
		idx = src.Index()
	}
	kind := func(id ids.AssetID) asset.ArtifactKind {
		if b, ok := asset.LookupBuiltin(id); ok {
			return b.Kind
		}
		if idx != nil {
			if e, ok := idx.Lookup(id); ok && !e.Missing && e.Error == "" {
				return e.Kind
			}
		}
		return ""
	}
	for _, p := range g.Portraits() {
		if k := kind(p.Sprite); k != asset.ArtTexture && k != asset.ArtSpriteRegion {
			return fmt.Errorf("missing or invalid portrait sprite %s", p.Sprite.String())
		}
		if !p.Animation.IsZero() && kind(p.Animation) != asset.ArtAnim {
			return fmt.Errorf("missing or invalid portrait animation %s", p.Animation.String())
		}
	}
	var missing error
	g.EachTake(func(line string, take dialogue.Take) {
		if missing == nil && kind(take.Clip) != asset.ArtAudio {
			missing = fmt.Errorf("line %q, %s take %q: missing or invalid audio clip %s", line, take.Language, take.ID, take.Clip.String())
		}
	})
	return missing
}

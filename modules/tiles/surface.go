package tiles

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/render/material"
	"go.akarpov.ru/aego/render/shader"
	"go.akarpov.ru/aego/render/texture"
)

type tileSurface struct {
	albedo, normal texture.Region
	emission       texture.Emission
	material       *material.Material
	lit            bool
}

func tileRegion(r texture.Region, crop [4]int32) texture.Region {
	if !r.IsZero() && crop[2] > 0 && crop[3] > 0 {
		return r.Sub(int(crop[0]), int(crop[1]), int(crop[2]), int(crop[3]))
	}
	return r
}

func resolveTileSurface(res asset.Resolver, alt *asset.TileAlternative, layer *material.Material) (tileSurface, bool) {
	reg, ok := res.Texture(alt.Sprite)
	if !ok {
		return tileSurface{}, false
	}
	s := tileSurface{albedo: tileRegion(reg, alt.Region), material: layer}
	if !alt.Material.IsZero() {
		ref := asset.NewRef[asset.Material](alt.Material)
		s.material, ok = ref.Material(res)
		if !ok || s.material.Shader().Domain != shader.DomainSprite {
			return tileSurface{}, false
		}
	}
	s.lit = s.material != nil && s.material.Shader().Features&shader.FeatureLighting != 0
	if !s.lit {
		return s, true
	}
	// Material maps address the whole local quad. Maps paired to a sprite or authored on the TileSet share its source-canvas crop.
	normal, explicit, _ := s.material.Normal()
	if !explicit {
		if !alt.Normal.IsZero() {
			normal, _ = res.Texture(alt.Normal)
		} else if pairs, ok := res.(asset.NormalSource); ok {
			_, normal, _ = pairs.NormalFor(alt.Sprite)
		}
		normal = tileRegion(normal, alt.Region)
	}
	s.normal = normal
	emission, explicit, _ := s.material.Emission()
	if !explicit {
		if !alt.Emission.IsZero() {
			if r, found := res.Texture(alt.Emission); found {
				emission = texture.Emission{Region: r, Mode: texture.EmissionRGB}
			}
		} else if pairs, ok := res.(asset.EmissionSource); ok {
			_, emission, _ = pairs.EmissionFor(alt.Sprite)
		}
		emission.Region = tileRegion(emission.Region, alt.Region)
	}
	s.emission = emission
	return s, true
}

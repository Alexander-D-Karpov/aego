package sceneload

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/render/mesh"
	"go.akarpov.ru/aego/render/texture"
)

type stubResolver struct {
	region texture.Region
}

func (s *stubResolver) Texture(ids.AssetID) (texture.Region, bool) {
	return s.region, !s.region.IsZero()
}

func (s *stubResolver) Mesh(ids.AssetID) (*mesh.Mesh, bool) {
	return nil, false
}

func (s *stubResolver) Scene(ids.AssetID) ([]byte, bool) {
	return nil, false
}

func (s *stubResolver) Prefab(ids.AssetID) ([]byte, bool) {
	return nil, false
}

func (s *stubResolver) Generation() uint32 {
	return 1
}

func (s *stubResolver) Subscribe(func(asset.Reloaded)) func() {
	return func() {}
}

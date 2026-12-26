package noise

import (
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	core "go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
)

type cacheSource struct {
	asset.Resolver
	source   []byte
	reads    int
	revision uint64
}

func (s *cacheSource) Data(ids.AssetID) ([]byte, bool)  { s.reads++; return s.source, true }
func (s *cacheSource) Table(ids.AssetID) ([]byte, bool) { return nil, false }
func (s *cacheSource) Revision() uint64                 { return s.revision }

func TestPreparedScriptSamplerTracksAssetRevision(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, Module{}); err != nil {
		t.Fatal(err)
	}
	src := &cacheSource{source: []byte("data version=1 type=\"noise.NoiseProfile\" { seed=1 }")}
	c := bind.Ctx{World: engine.NewWorld("noise"), Scene: scene.New(types, src, scene.Options{})}
	c.World.SetView(samplerService, &samplerCache{})
	ref := data.Ref[core.Config]{ID: ids.AssetID{Lo: 1}}
	s, err := load(&c, ref)
	if err != nil || s.Identity().Seed != 1 {
		t.Fatalf("prepare: %v", err)
	}
	if n := testing.AllocsPerRun(100, func() { _, err = load(&c, ref) }); n != 0 || err != nil || src.reads != 1 {
		t.Fatalf("%g allocations, %d reads: %v", n, src.reads, err)
	}
	src.source = []byte("data version=1 type=\"noise.NoiseProfile\" { seed=-9007199254740993 }")
	src.revision++
	s, err = load(&c, ref)
	if err != nil || s.Identity().Seed != -9007199254740993 || src.reads != 2 {
		t.Fatalf("reload reads=%d: %v", src.reads, err)
	}
}

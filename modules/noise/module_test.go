package noise_test

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/core/ids"
	core "go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/engine/base"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/modules/noise"
	"go.akarpov.ru/aego/script/bind"
	"go.akarpov.ru/aego/script/diag"
	"go.akarpov.ru/aego/script/harness"
	"go.akarpov.ru/aego/script/stdlib"
	"go.akarpov.ru/aego/script/vm"
	"go.akarpov.ru/aego/script/workspace"
)

type profiles map[ids.AssetID][]byte

func (p profiles) Data(id ids.AssetID) ([]byte, bool) { b, ok := p[id]; return b, ok }
func (p profiles) Table(ids.AssetID) ([]byte, bool)   { return nil, false }

func TestNoiseProfileInheritanceAndInt64(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Load(types, nil, noise.Module{}); err != nil {
		t.Fatal(err)
	}
	baseID, id := ids.AssetID{Lo: 1}, ids.AssetID{Lo: 2}
	for _, seed := range []int64{0, 1, -1, 9007199254740993, math.MinInt64, math.MaxInt64} {
		src := profiles{
			baseID: fmt.Appendf(nil, "data version=1 type=%q {\nseed=%d\nfrequency=0.125\n}\n", noise.NameProfile, seed),
			id:     fmt.Appendf(nil, "data version=1 type=%q base=%q {\noctaves=8\n}\n", noise.NameProfile, baseID.String()),
		}
		l := data.NewLibrary(types.Schema(), src)
		p, err := data.Get[core.Config](l, id)
		if err != nil {
			t.Fatal(err)
		}
		if p.Seed != seed || p.Frequency != .125 || p.Octaves != 8 || p.Dimensions != core.D2 {
			t.Fatalf("inherited profile: %+v, seed %d", p, seed)
		}
		s, err := core.Prepare(*p)
		if err != nil || s.Identity().Seed != seed {
			t.Fatalf("prepare: %v", err)
		}
	}
}

func TestNoiseScriptContract(t *testing.T) {
	types, err := base.NewTypes()
	if err != nil {
		t.Fatal(err)
	}
	b := bind.New()
	stdlib.Install(b, stdlib.Options{Testing: true})
	if _, err := module.Load(types, b, noise.Module{}); err != nil {
		t.Fatal(err)
	}
	if err := b.Freeze(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "scripts", "field")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const src = `package field

import "aego/noise"
import "aego/testing"

func Sample2D(p AssetRef<NoiseProfile>, xy Vec2) float {
	return noise.Sample2(p, xy) + noise.SampleCell2(p, -2147483647, 0, xy)
}

func Sample3D(p AssetRef<NoiseProfile>, xyz Vec3) float {
	return noise.Sample3(p, xyz) + noise.SampleCell3(p, 1, -2, 3, xyz)
}

func TestRawPerlin() {
	if noise.Perlin2(9007199254740993, Vec2{X: 1.25, Y: -3.75}) != -0.1661210060119629 {
		testing.Equal(1, 0)
	}
	p := Vec3{X: 1.125, Y: -2.25, Z: 0.75}
	if noise.FBM3(-1, p, 1, 2, 1) != noise.Perlin3(-1, p) ||
		noise.FBM2(9007199254740993, Vec2{1.25, -3.75}, 16, 2, 0) != -0.1661210060119629 {
		testing.Equal(1, 0)
	}
	if noise.Perlin3(0, p) != 0.0288838371634 ||
		noise.Perlin3(1, p) != -0.120503775775 ||
		noise.Perlin3(-1, p) != -0.0330938249826 ||
		noise.Perlin3(9007199254740993, p) != -0.210022717714 ||
		noise.Perlin3(-9223372036854775808, p) != 0.0586120598018 ||
		noise.Perlin3(9223372036854775807, p) != -0.220713213086 {
		testing.Equal(1, 0)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "noise_test.aes"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := workspace.Open(workspace.Config{Root: root, Module: "game", Bindings: b.Table()})
	if err != nil {
		t.Fatal(err)
	}
	g, ds := w.BuildWith(workspace.BuildOptions{IncludeTests: true})
	if diag.HasErrors(ds) {
		var out bytes.Buffer
		diag.Print(&out, g.Sources, ds)
		t.Fatal(out.String())
	}
	rep, err := harness.Run(g, b, &bind.Ctx{}, harness.Options{VM: vm.Options{Budget: 100_000}})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Passed != 1 || rep.Failed != 0 {
		var out bytes.Buffer
		rep.Print(&out, true)
		t.Fatal(out.String())
	}
}

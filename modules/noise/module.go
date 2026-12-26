package noise

import (
	"errors"
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	core "go.akarpov.ru/aego/core/noise"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/bind"
)

const (
	ID           = "noise"
	ScriptModule = "aego/noise"
	NameProfile  = ID + ".NoiseProfile"
	CodeProfile  = "NOI001"
	CodeVersion  = "NOI002"
)

type Module struct{}

func (Module) IconDir() string { return "modules/noise/res/icons/src" }
func (Module) Info() module.Info {
	return module.Info{ID: ID, Version: engine.Version, Builtin: true, DisplayName: "Noise", DocsIcon: "noise.profile", Codes: []string{CodeProfile, CodeVersion}}
}

func (Module) Register(r *module.Registry) error {
	if err := errors.Join(
		module.Enum[core.Algorithm](r, ID+".Algorithm", schema.EnumValue{Name: "perlin", Value: int64(core.Perlin)}),
		module.Enum[core.Dimensions](r, ID+".Dimensions", schema.EnumValue{Name: "d2", Value: int64(core.D2)}, schema.EnumValue{Name: "d3", Value: int64(core.D3)}),
		module.Enum[core.Fractal](r, ID+".Fractal", schema.EnumValue{Name: "none", Value: int64(core.None)}, schema.EnumValue{Name: "fbm", Value: int64(core.FBM)}),
		module.Enum[core.OutputRange](r, ID+".OutputRange", schema.EnumValue{Name: "signed", Value: int64(core.Signed)}, schema.EnumValue{Name: "unit", Value: int64(core.Unit)}),
	); err != nil {
		return err
	}
	if err := module.DataType[core.Config](r, schema.Name(NameProfile),
		schema.Doc("Parameters of a deterministic CPU noise field."),
		schema.FieldDoc("algorithm", "Algorithm family; v1 supports Perlin."),
		schema.FieldDoc("algorithmVersion", "Numerical contract version; v1 is required."),
		schema.FieldDoc("dimensions", "Choose a 2D field or a 3D field."),
		schema.FieldDoc("seed", "Signed 64-bit seed independent of the world RNG."),
		schema.FieldDoc("frequency", "Positive lattice frequency per unit of input."),
		schema.FieldDoc("offset", "Offset in input units before applying frequency; Z has no effect on 2D."),
		schema.FieldDoc("fractal", "Single layer or fBM."),
		schema.FieldDoc("octaves", "Number of fBM layers, from 1 to 16."),
		schema.FieldDoc("lacunarity", "Positive frequency multiplier for each fBM layer."),
		schema.FieldDoc("gain", "Amplitude multiplier for each fBM layer, from 0 to 1."),
		schema.FieldDoc("outputRange", "Signed output [-1,1] or unit output [0,1]."),
	).Display("Noise Profile").Icon("noise.profile").Default(core.Default).Validate(validate).Err(); err != nil {
		return err
	}
	registerDocs(r)
	if b := r.Bindings(); b != nil {
		if err := errors.Join(
			bind.AssetRefType[data.Ref[core.Config]](b, bind.DataPrefix+"NoiseProfile"),
			bind.AssetRefType[data.TableRef[core.Config]](b, bind.TablePrefix+"NoiseProfile"),
		); err != nil {
			return err
		}
		if _, err := bind.DataAccess(b, "NoiseProfile", bind.DataLoaders[core.Config]{
			Record: func(c *bind.Ctx, id ids.AssetID) (*core.Config, error) {
				l, err := library(c)
				if err != nil {
					return nil, err
				}
				return profile(l, id)
			},
			Row: func(c *bind.Ctx, id ids.AssetID, row string) (*core.Config, bool, error) {
				l, err := library(c)
				if err != nil {
					return nil, false, err
				}
				return data.Row[core.Config](l, id, row)
			},
			Rows: func(c *bind.Ctx, id ids.AssetID) (int, error) {
				l, err := library(c)
				if err != nil {
					return 0, err
				}
				t, err := l.Table(id)
				if err != nil {
					return 0, err
				}
				if t.Type.FullName != NameProfile {
					return 0, fmt.Errorf("noise: asset %s is not a NoiseProfile table", id.Short())
				}
				return len(t.IDs), nil
			},
		}, bind.Doc("NoiseProfile configures a deterministic positional field.")); err != nil {
			return err
		}
		registerScript(r.ScriptModule(ScriptModule))
	}
	return nil
}

func validate(c *core.Config) []problems.Diagnostic {
	_, err := core.Prepare(*c)
	if err == nil {
		return nil
	}
	code := CodeProfile
	if errors.Is(err, core.ErrVersion) {
		code = CodeVersion
	}
	return []problems.Diagnostic{{Code: code, Severity: problems.Error, BlocksPlay: true, Message: err.Error()}}
}

func library(c *bind.Ctx) (*data.Library, error) {
	if c.Scene == nil {
		return nil, data.ErrNoSource
	}
	src, ok := c.Scene.Resolver().(asset.DataSource)
	if !ok {
		return nil, data.ErrNoSource
	}
	return data.NewLibrary(c.Scene.Registry(), src), nil
}

func profile(l *data.Library, id ids.AssetID) (*core.Config, error) {
	if id.IsZero() {
		return nil, errors.New("noise: missing NoiseProfile reference")
	}
	rec, err := l.Record(id)
	if err != nil {
		return nil, err
	}
	if rec.Type.FullName != NameProfile {
		return nil, fmt.Errorf("noise: asset %s is not a NoiseProfile", id.Short())
	}
	if len(rec.Issues) > 0 {
		return nil, fmt.Errorf("noise: asset %s: %s", id.Short(), rec.Issues[0])
	}
	return (*core.Config)(rec.Ptr), nil
}

// The last effective profile is shared by samplers on the world thread.
const samplerService = ID + ".sampler"

type samplerCache struct {
	scene     *scene.Scene
	profileID ids.AssetID
	revision  uint64
	record    *core.Config
	valid     bool
	config    core.Config
	sampler   core.Sampler
}

func (Module) AttachWorld(ctx *module.AttachContext) error {
	if ctx.World != nil {
		ctx.World.SetView(samplerService, &samplerCache{})
	}
	return nil
}

func (Module) DetachWorld(ctx *module.AttachContext) {
	if ctx.World != nil {
		ctx.World.RemoveService(samplerService)
	}
}

func (cache *samplerCache) prepare(config core.Config) (*core.Sampler, error) {
	if cache.valid && cache.config == config {
		return &cache.sampler, nil
	}
	prepared, err := core.Prepare(config)
	if err != nil {
		return nil, err
	}
	cache.config, cache.sampler, cache.valid = config, prepared, true
	return &cache.sampler, nil
}

func load(c *bind.Ctx, ref data.Ref[core.Config]) (*core.Sampler, error) {
	cache, ok := engine.ServiceOf[*samplerCache](c.World, samplerService)
	if !ok {
		cache = &samplerCache{}
	}
	if c.Scene == nil {
		return nil, data.ErrNoSource
	}
	resolver, versioned := c.Scene.Resolver().(interface{ Revision() uint64 })
	var revision uint64
	if versioned {
		revision = resolver.Revision()
		if cache.record != nil && cache.scene == c.Scene && cache.profileID == ref.ID && cache.revision == revision {
			return cache.prepare(*cache.record)
		}
	}
	l, err := library(c)
	if err != nil {
		return nil, err
	}
	p, err := profile(l, ref.ID)
	if err != nil {
		return nil, err
	}
	if versioned {
		cache.scene, cache.profileID, cache.revision, cache.record = c.Scene, ref.ID, revision, p
	}
	return cache.prepare(*p)
}

func sample(c *bind.Ctx, v float32, err error) float32 {
	c.FailErr(err)
	return v
}

func fractalSampler(c *bind.Ctx, dimensions core.Dimensions, seed, octaves int64, lacunarity, gain float32) (*core.Sampler, error) {
	if octaves < 1 || octaves > core.MaxOctaves {
		return nil, fmt.Errorf("noise: octaves must be between 1 and %d", core.MaxOctaves)
	}
	config := core.Default()
	config.Dimensions, config.Seed, config.Frequency = dimensions, seed, 1
	config.Octaves, config.Lacunarity, config.Gain = int32(octaves), lacunarity, gain
	cache, ok := engine.ServiceOf[*samplerCache](c.World, samplerService)
	if !ok {
		cache = &samplerCache{}
	}
	return cache.prepare(config)
}

func registerScript(m *bind.Module) {
	bind.Func2(m, "Perlin2", func(c *bind.Ctx, seed int64, p mathx.Vec2) float32 {
		v, err := core.Perlin2(seed, float64(p.X), float64(p.Y))
		return sample(c, v, err)
	}, bind.Doc("Samples signed v1 Perlin at a 2D lattice position."), bind.Params("seed", "position"))
	bind.Func2(m, "Perlin3", func(c *bind.Ctx, seed int64, p mathx.Vec3) float32 {
		v, err := core.Perlin3(seed, float64(p.X), float64(p.Y), float64(p.Z))
		return sample(c, v, err)
	}, bind.Doc("Samples signed v1 Perlin at a 3D lattice position."), bind.Params("seed", "position"))
	bind.Func5(m, "FBM2", func(c *bind.Ctx, seed int64, p mathx.Vec2, octaves int64, lacunarity, gain float32) float32 {
		s, err := fractalSampler(c, core.D2, seed, octaves, lacunarity, gain)
		if err != nil {
			return sample(c, 0, err)
		}
		v, err := s.Sample2(float64(p.X), float64(p.Y))
		return sample(c, v, err)
	}, bind.Doc("Samples signed v1 fBM at a 2D lattice position."), bind.Params("seed", "position", "octaves", "lacunarity", "gain"))
	bind.Func5(m, "FBM3", func(c *bind.Ctx, seed int64, p mathx.Vec3, octaves int64, lacunarity, gain float32) float32 {
		s, err := fractalSampler(c, core.D3, seed, octaves, lacunarity, gain)
		if err != nil {
			return sample(c, 0, err)
		}
		v, err := s.Sample3(float64(p.X), float64(p.Y), float64(p.Z))
		return sample(c, v, err)
	}, bind.Doc("Samples signed v1 fBM at a 3D lattice position."), bind.Params("seed", "position", "octaves", "lacunarity", "gain"))
	bind.Func2(m, "Sample2", func(c *bind.Ctx, ref data.Ref[core.Config], p mathx.Vec2) float32 {
		s, err := load(c, ref)
		if err != nil {
			return sample(c, 0, err)
		}
		v, err := s.Sample2(float64(p.X), float64(p.Y))
		return sample(c, v, err)
	}, bind.Doc("Applies a 2D NoiseProfile to a position."), bind.Params("profile", "position"))
	bind.Func2(m, "Sample3", func(c *bind.Ctx, ref data.Ref[core.Config], p mathx.Vec3) float32 {
		s, err := load(c, ref)
		if err != nil {
			return sample(c, 0, err)
		}
		v, err := s.Sample3(float64(p.X), float64(p.Y), float64(p.Z))
		return sample(c, v, err)
	}, bind.Doc("Applies a 3D NoiseProfile to a position."), bind.Params("profile", "position"))
	axis := func(cell int64, local float32) core.Axis { return core.Axis{Cell: cell, Local: float64(local)} }
	bind.Func4(m, "SampleCell2", func(c *bind.Ctx, ref data.Ref[core.Config], x, y int64, p mathx.Vec2) float32 {
		s, err := load(c, ref)
		if err != nil {
			return sample(c, 0, err)
		}
		v, err := s.SampleCell2(axis(x, p.X), axis(y, p.Y))
		return sample(c, v, err)
	}, bind.Doc("Samples a 2D profile without narrowing global cell coordinates to float32."), bind.Params("profile", "x", "y", "local"))
	bind.Func5(m, "SampleCell3", func(c *bind.Ctx, ref data.Ref[core.Config], x, y, z int64, p mathx.Vec3) float32 {
		s, err := load(c, ref)
		if err != nil {
			return sample(c, 0, err)
		}
		v, err := s.SampleCell3(axis(x, p.X), axis(y, p.Y), axis(z, p.Z))
		return sample(c, v, err)
	}, bind.Doc("Samples a 3D profile without narrowing global cell coordinates to float32."), bind.Params("profile", "x", "y", "z", "local"))
}

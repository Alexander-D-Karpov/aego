package frame

import (
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/gpu"
	"go.akarpov.ru/aego/render/sprite"
	"go.akarpov.ru/aego/scene"
)

func RegisterTypes(t *scene.Types) error {
	r := t.Schema()
	if err := schema.RegisterEnum[sprite.BlendMode](r, "engine.BlendMode",
		schema.EnumValue{Name: "premultiplied", Value: int64(sprite.BlendPremultiplied)},
		schema.EnumValue{Name: "opaque", Value: int64(sprite.BlendOpaque)},
		schema.EnumValue{Name: "additive", Value: int64(sprite.BlendAdditive)},
	); err != nil {
		return err
	}
	return schema.RegisterEnum[gpu.FilterMode](r, "engine.FilterMode",
		schema.EnumValue{Name: "nearest", Value: int64(gpu.FilterNearest)},
		schema.EnumValue{Name: "linear", Value: int64(gpu.FilterLinear)},
	)
}

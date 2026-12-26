package bind

import (
	"reflect"
	"unsafe"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/abi"
	"go.akarpov.ru/aego/script/vm"
)

type codec[T any] struct {
	ref   abi.TypeRef
	slots int
	get   func(m *vm.Machine, w []vm.Value) T
	put   func(m *vm.Machine, w []vm.Value, v T)
}

var (
	tVec2     = reflect.TypeFor[mathx.Vec2]()
	tVec3     = reflect.TypeFor[mathx.Vec3]()
	tColor    = reflect.TypeFor[mathx.Color]()
	tQuat     = reflect.TypeFor[mathx.Quat]()
	tRect     = reflect.TypeFor[mathx.Rect]()
	tT2       = reflect.TypeFor[scene.Transform2D]()
	tT3       = reflect.TypeFor[scene.Transform3D]()
	tNode     = reflect.TypeFor[scene.NodeHandle]()
	tTex      = reflect.TypeFor[asset.Ref[asset.Texture]]()
	tScene    = reflect.TypeFor[asset.Ref[asset.Scene]]()
	tPrefab   = reflect.TypeFor[asset.Ref[asset.Prefab]]()
	tMesh     = reflect.TypeFor[asset.Ref[asset.Mesh]]()
	tMaterial = reflect.TypeFor[asset.Ref[asset.Material]]()
	tSequence = reflect.TypeFor[asset.Ref[asset.Sequence]]()
	tVideo    = reflect.TypeFor[asset.Ref[asset.Video]]()
	tDialogue = reflect.TypeFor[asset.Ref[asset.Dialogue]]()
	tShader   = reflect.TypeFor[asset.Ref[asset.Shader]]()
	tCurve    = reflect.TypeFor[Curve]()
)

func cast[T, U any](u U) T {
	return *(*T)(unsafe.Pointer(&u))
}

func Vec2Of(v vm.Value) mathx.Vec2 {
	return mathx.Vec2{X: v.Lane(0), Y: v.Lane(1)}
}

func Vec2Value(p mathx.Vec2) vm.Value {
	return vm.Vec(p.X, p.Y, 0, 0)
}

func Vec3Of(v vm.Value) mathx.Vec3 {
	return mathx.Vec3{X: v.Lane(0), Y: v.Lane(1), Z: v.Lane(2)}
}

func Vec3Value(p mathx.Vec3) vm.Value {
	return vm.Vec(p.X, p.Y, p.Z, 0)
}

func ColorOf(v vm.Value) mathx.Color {
	return mathx.Color{R: v.Lane(0), G: v.Lane(1), B: v.Lane(2), A: v.Lane(3)}
}

func ColorValue(c mathx.Color) vm.Value {
	return vm.Vec(c.R, c.G, c.B, c.A)
}

func QuatOf(v vm.Value) mathx.Quat {
	return mathx.Quat{X: v.Lane(0), Y: v.Lane(1), Z: v.Lane(2), W: v.Lane(3)}
}

func QuatValue(q mathx.Quat) vm.Value {
	return vm.Vec(q.X, q.Y, q.Z, q.W)
}

func RectOf(v vm.Value) mathx.Rect {
	return mathx.Rect{X: v.Lane(0), Y: v.Lane(1), W: v.Lane(2), H: v.Lane(3)}
}

func RectValue(r mathx.Rect) vm.Value {
	return vm.Vec(r.X, r.Y, r.W, r.H)
}

func NodeValue(h scene.NodeHandle) vm.Value {
	return vm.Value{A: uint64(h.Gen)<<32 | uint64(h.Index)}
}

func NodeOf(v vm.Value) scene.NodeHandle {
	return scene.NodeHandle{Index: uint32(v.A), Gen: uint32(v.A >> 32)}
}

func AssetValue(id ids.AssetID) vm.Value {
	return vm.Value{A: id.Hi, B: id.Lo}
}

func AssetOf(v vm.Value) ids.AssetID {
	return ids.AssetID{Hi: v.A, Lo: v.B}
}

type outer interface {
	outCodec(r *Registry) (any, error)
}

// Keep frequent calls direct without instantiating every conversion for every binding.
func builtinCodec(t reflect.Type) any {
	switch t {
	case tCurve:
		c := codec[Curve]{slots: 1}
		curveCodec(&c)
		return c
	case reflect.TypeFor[int64]():
		return codec[int64]{
			ref: abi.T(abi.Int), slots: 1,
			get: func(_ *vm.Machine, w []vm.Value) int64 { return w[0].Int() },
			put: func(_ *vm.Machine, w []vm.Value, v int64) { w[0] = vm.Int(v) },
		}
	case reflect.TypeFor[bool]():
		return codec[bool]{
			ref: abi.T(abi.Bool), slots: 1,
			get: func(_ *vm.Machine, w []vm.Value) bool { return w[0].Bool() },
			put: func(_ *vm.Machine, w []vm.Value, v bool) { w[0] = vm.Bool(v) },
		}
	case reflect.TypeFor[float32]():
		return codec[float32]{
			ref: abi.T(abi.Float), slots: 1,
			get: func(_ *vm.Machine, w []vm.Value) float32 { return w[0].Float() },
			put: func(_ *vm.Machine, w []vm.Value, v float32) { w[0] = vm.Float(v) },
		}
	case reflect.TypeFor[mathx.Vec2]():
		return codec[mathx.Vec2]{
			ref: abi.T(abi.Vec2), slots: 1,
			get: func(_ *vm.Machine, w []vm.Value) mathx.Vec2 { return Vec2Of(w[0]) },
			put: func(_ *vm.Machine, w []vm.Value, v mathx.Vec2) { w[0] = Vec2Value(v) },
		}
	case reflect.TypeFor[scene.NodeHandle]():
		return codec[scene.NodeHandle]{
			ref: abi.T(abi.NodeRef), slots: 1,
			get: func(_ *vm.Machine, w []vm.Value) scene.NodeHandle { return NodeOf(w[0]) },
			put: func(_ *vm.Machine, w []vm.Value, v scene.NodeHandle) { w[0] = NodeValue(v) },
		}
	}
	return nil
}

func codecOf[T any](r *Registry) (codec[T], error) {
	var zero T
	if o, ok := any(zero).(outer); ok {
		c, err := o.outCodec(r)
		if err != nil {
			return codec[T]{}, err
		}
		return c.(codec[T]), nil
	}
	rt := reflect.TypeFor[T]()
	if h, ok := r.handles[rt]; ok {
		return h.(codec[T]), nil
	}
	if b := builtinCodec(rt); b != nil {
		return b.(codec[T]), nil
	}
	c := codec[T]{slots: 1}
	if rt.Kind() == reflect.String {
		c.ref = abi.T(abi.String)
		c.get = func(m *vm.Machine, w []vm.Value) T {
			s, _ := m.Str(w[0])
			return cast[T](s)
		}
		c.put = func(m *vm.Machine, w []vm.Value, v T) { w[0] = m.HostString(cast[string](v)) }
	} else {
		ref, fields, slots, err := r.valueLayout(rt)
		if err != nil {
			return c, err
		}
		c.ref, c.slots = ref, slots
		c.get = func(_ *vm.Machine, w []vm.Value) T {
			var v T
			decodeLeaves(unsafe.Pointer(&v), fields, w)
			return v
		}
		c.put = func(_ *vm.Machine, w []vm.Value, v T) {
			encodeLeaves(unsafe.Pointer(&v), fields, w)
		}
	}
	return c, nil
}

// Compile a single field layout at registration, shared with the struct marshaller.
func (r *Registry) valueLayout(t reflect.Type) (abi.TypeRef, []leaf, int, error) {
	switch t {
	case tT2:
		return abi.T(abi.Transform2D), []leaf{
			{kind: lVec2, off: unsafe.Offsetof(scene.Transform2D{}.Position)},
			{kind: lF32, off: unsafe.Offsetof(scene.Transform2D{}.Rotation), slot: 1},
			{kind: lVec2, off: unsafe.Offsetof(scene.Transform2D{}.Scale), slot: 2},
		}, 3, nil
	case tT3:
		return abi.T(abi.Transform3D), []leaf{
			{kind: lVec3, off: unsafe.Offsetof(scene.Transform3D{}.Position)},
			{kind: lVec4, off: unsafe.Offsetof(scene.Transform3D{}.Rotation), slot: 1},
			{kind: lVec3, off: unsafe.Offsetof(scene.Transform3D{}.Scale), slot: 2},
		}, 3, nil
	}
	return r.leafFor(t)
}

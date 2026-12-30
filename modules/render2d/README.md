# 2D rendering

Draw sprites and meshes through 2D cameras. Use lights, materials and a post-processing stack to control the final image.

[`render2d.New()`](module.go) registers as `render2d`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

Start with the [render components](components.go) and [light components](lighting_components.go). The [lighting module](lighting_module.go) connects lighting to the renderer.

## Example

Place two overlapping sprites in view and change their draw order. Then add a vignette to one of two cameras. Compare the edges in each viewport.

[Sprites](res/docs/sprites.md) · [Materials](res/docs/materials.md) · [Post-processing](res/docs/postprocess.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/render2d -run '^TestPostProcessComposedCameraCoverage$'
```

[All modules](../README.md)

# 3D rendering

Render textured meshes through a perspective or orthographic camera.

[`render3d.New()`](module.go) registers as `render3d`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

Configure a `Camera3D` and `MeshRenderer` using the [components](components.go). The [render systems](systems.go) prepare camera and mesh data.

## Example

Place two equal meshes at different distances inside the clipping range. With perspective the farther one appears smaller. Switch to orthographic projection to compare their sizes.

[Projection tests](camera_test.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/render3d -run '^TestCameraViewProjection$'
```

[All modules](../README.md)

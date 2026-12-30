# 2D physics

Simulate rigid bodies, joints and contacts. Use queries to find the first obstacle or inspect overlaps.

[`physics.New()`](module.go) registers as `physics`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

See the [components](components/), [simulation systems](systems/) and [physics world](world/). [Shape conversion](shapes.go) connects authored contours to the solver.

## Example

Cast a ray at a wall, change the geometry and advance one fixed tick. Rewind to the previous tick and check that the ray hits the original wall.

[Physics guide](res/docs/physics.md) · [Query tests](queries_test.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/physics -run '^TestStaticGeometryRaycastsAndRewind$'
```

[All modules](../README.md)

# Camera control

Select a virtual camera for each output and blend between views. Follow, zones and shake contribute to the final pose.

[`camera.New()`](module.go) registers as `camera`. Include [`script`](../scripting/README.md) in a custom catalog.

Inspect [component settings](components.go), [follow](follow.go), [zone selection](zones.go) and [blending](blend.go). [Camera2D](../render2d/res/docs/cameras.md) owns the rendered view.

## Example

Give two virtual cameras the same output. Raise the second camera’s priority while the target moves and vary its blend time. Check which camera wins and when the transition ends.

[Camera guide](res/docs/camera.md) · [Output selection](res/docs/output-selector.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/camera -run '^TestFollowConvergesAcrossRates$'
```

[All modules](../README.md)

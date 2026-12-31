# Animation

Play individual clips or drive an Animator from a state machine. Use a controller when transitions depend on gameplay parameters.

[`animation.New()`](module.go) registers as `animation`. Include [`script`](../scripting/README.md) in a custom catalog.

Start with the [clip and controller formats](../../anim/) and [state machine](controller/). The [Animator step](animator_step.go) advances playback. [Editor tools](editor/) edit the source assets.

## Example

Compare a clip at two playback speeds. Then change a controller parameter while keeping the playback speed constant. A transition can select a different clip without changing how quickly it plays.

[Animation guide](res/docs/animation.md) · [File formats](res/docs/formats.md) · [Script API](res/docs/api.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/animation -run '^TestPortraitSampling$'
```

[All modules](../README.md)

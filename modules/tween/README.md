# Tweens and timers

Animate properties, wait for intervals and combine actions into sequences.

[`tween.New()`](module.go) registers as `tween`. Include [`script`](../scripting/README.md) in a custom catalog.

See the [actions](action.go), [targets](target.go) and [timers](timer.go). The [service](service.go) advances active sequences and [keyframes](keyframe.go) preserve their progress.

## Example

Move an object, wait and move it back. Advance the sequence one step at a time to see where the second movement begins.

[Tween guide](res/docs/tween.md) · [Script bindings](script.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/tween -run '^TestSequenceRunsInOrder$'
```

[All modules](../README.md)

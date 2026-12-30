# Debug drawing

Draw temporary guides for positions, directions and shapes. Each world owns its own drawings and lifetimes.

[`debug.New()`](module.go) registers as `debug`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [service](service.go) keeps track of the drawings. [Script bindings](script.go) expose `aego/debug`. [Keyframes](keyframe.go) handle state during rewind.

## Example

Draw a line from an actor to its target for a short interval. Advance beyond its lifetime and verify that it disappears. Use the [script test](script_timed_test.go) to see how a timed request reaches the service.

[Drawing guide](res/docs/debug.md) · [Script API](res/docs/api.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/debug -run '^TestTimedScriptDrawBindings$'
```

[All modules](../README.md)

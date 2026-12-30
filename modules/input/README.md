# Input actions

Map device events to game actions and preserve their order across simulation ticks. Record an action stream to replay it without the original devices.

[`input.New()`](module.go) registers as `input`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

Start with [bindings](binding.go) and the [reader](reader.go). [Recording](record.go) encodes input with the project, seed and fixed rate. The [editor](editor/) exposes binding controls.

## Example

Press and release a button between two fixed ticks. Verify that both edges arrive in order on the next tick and that a second tick does not repeat them.

[Input guide](res/docs/input.md) · [Recording example](../../examples/last-signal/tests/scenarios/)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/input -run '^TestFixedQueuePreservesFourEdges$'
```

[All modules](../README.md)

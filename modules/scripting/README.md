# Aego Script

Run compiled game scripts and connect their methods to engine events.

[`scripting.New(options)`](module.go) registers as `script`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

Pass [standard library options](../../script/stdlib/) when assembling the module. See [runtime registration](runtime.go), [event delivery](events.go) and [method binding](methods.go). The [script toolchain](../../script/) also contains the compiler and VM.

## Example

Attach a script with a typed callback to a node. Trigger the corresponding event and check that the callback receives the expected argument. The binding test also checks diagnostics.

[Language guide](res/docs/language.md) · [Standard library](res/docs/stdlib.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/scripting -run '^TestTypedMethodIsBoundWithoutWarning$'
```

[All modules](../README.md)

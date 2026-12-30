# Saved games

Save player progress and restore changes to individual level instances.

[`savegame.New()`](module.go) registers as `save`. Include [`script`](../scripting/README.md) and [`spawn`](../spawn/README.md) in a custom catalog.

The [service](service.go) coordinates [capture](capture.go) and [restore](apply.go). [Reference handling](refs.go) reconnects objects and [receipts](receipt.go) track completed operations.

## Example

Mark a node with `save.Persist`, move it and save. After the save completes, move it again and load the slot. Repeat with `NoTransform` enabled and compare the positions.

[Persistence guide](res/docs/persistence.md) · [Script bindings](script.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/savegame -run '^TestSceneProgressIsolation$'
```

[All modules](../README.md)

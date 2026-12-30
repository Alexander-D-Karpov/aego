# Spawning and pooling

Create instances from prefabs and reuse them through pools.

[`spawn.New()`](module.go) registers as `spawn`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

The [service](service.go) manages the instance lifecycle. See [script operations](script.go) for the available commands and [keyframes](keyframe.go) for rewind state.

## Example

Prewarm a pool for a projectile prefab. Fire, despawn and fire again. Check the script state on the reused projectile before it starts moving.

[Spawning guide](res/docs/spawn.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/spawn -run '^TestPoolPrewarmsAndWaitsForScripts$'
```

[All modules](../README.md)

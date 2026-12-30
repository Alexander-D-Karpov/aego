# Gameplay components

Combine movement, damage, state changes and respawns on scene nodes. Use the components separately when a game only needs part of that behaviour.

[`gameplay.New()`](module.go) registers as `gameplay`. Include [`physics`](../physics/README.md) and [`script`](../scripting/README.md) in a custom catalog.

[Movement](motion.go) and the [motion solver](motion_solve.go) use the physics contracts. [Combat](combat.go) handles damage and health. [State transitions](fsm.go) and [persistence](persist.go) keep gameplay state on the owning instance.

## Example

Open the [platformer](../../examples/platformer-stable/). Change the player’s movement speed, run into a wall and compare desired motion with the resulting displacement.

[Gameplay guide](res/docs/gameplay.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/gameplay -run '^TestMoveIntent$'
```

[All modules](../README.md)

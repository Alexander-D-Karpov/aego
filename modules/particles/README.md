# Particles

Emit sprites from a point, edge or mask and vary their appearance over time.

[`particles.New()`](module.go) registers as `particles`. Include [`render2d`](../render2d/README.md) in a custom catalog.

The [component](component.go) holds emitter settings. The [service](service.go) advances the simulation, the [pool](pool.go) holds live particles and [extraction](extract.go) prepares the draw data.

## Example

Move an emitter while it runs. In local space its live particles travel with it. In world space the trail remains behind. Repeat with the same seed to compare the trajectories.

[Particle systems](res/docs/particles.md) · [Presets](presets.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/particles -run '^TestParticleSnapshotCloneCoversMutableFields$'
```

[All modules](../README.md)

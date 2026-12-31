# Tiles and levels

Build chunked tilemaps, import levels and connect terrain, collision and navigation.

[`tiles.New()`](module.go) registers as `tiles`. The [built-in catalog](../../app/assembly/builtin/builtin.go) declares no other required module.

Start with [chunks](chunk.go) and [terrain rules](terrain.go). The [Tiled](import_tiled.go) and [LDtk](import_ldtk.go) importers map external assets into the project. Inspect [reimport](reimport.go) before changing how source identities are matched.

## Example

Import a map with an external level and an IntGrid layer. Edit a cell locally, change the same cell at the source and inspect the conflict before applying the reimport.

[Tilemaps](res/docs/tiles.md) · [Navigation](../../navigation/README.md)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/tiles -run '^TestLDtkImportExternalAndRefs$'
```

[All modules](../README.md)

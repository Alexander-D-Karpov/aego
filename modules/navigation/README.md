# 2D navigation

Find paths on a cell grid or across walkable polygons.

The [tiles module](../tiles/README.md) registers the scene components. The two packages here have no separate catalog entry.

Start with [NewNavGrid2D](grid/grid.go) and the [grid search](grid/search.go) for tile maps. Use [NewNavMesh2D](mesh/mesh.go) and the [mesh baker](mesh/bake.go) for polygons.

## Example

Open the [top-down example](../../examples/topdown/). Start a route, block a cell ahead and request a new route. Compare the search revision before and after the edit.

[Clearance tests](mesh/clearance_test.go) · [Tile integration](../tiles/navmesh.go)

## Check from the repository root

```sh
go test -tags aego_nonative ./modules/navigation/grid -run '^TestGridRequestBudgetRewindAndInvalidation$'
```

[All modules](../README.md)

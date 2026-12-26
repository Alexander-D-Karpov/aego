---
id: tiles
title: Tilemaps, levels and navigation
icon: cat.tiles
group: gameplay
order: 45
---

# Tilemaps, levels and navigation

Choose **New tile set** in the Assets browser. In its document select an atlas image and set the tile dimensions, margin and spacing in pixels. The grid previews the slice. **Add tiles from atlas** adds complete cells in one Undo step. Repeating a slice preserves existing tiles and their IDs. Select a tile to rename it or change walkability, then save the document.

Click a tile on the atlas or search by name and tags. **Add alternative** copies the selected variant under a new ID. Choose **Image from tile** to reuse any sliced region in this set and edit its selection weight.

To paint, select a Tilemap2D layer in the scene, open a saved tile set, and choose a tile or alternative. The document shows the target scene and layer. Choose Freehand, Line, Rectangle or Flood fill, then **Paint in Scene View**. Click for one cell or drag between cells for a line or rectangle. Flood fill uses the connected area within the existing layer bounds. Freehand fills gaps between pointer positions. Release the pointer to finish one Undo step. You can immediately start the next stroke. Press Esc to leave the tool.

In **Navigation & AI**, select a placement prefab, seed, density multiplier and spacing in cells. Choose **Scatter prefabs in Scene View** and drag the corners of a rectangle. The brush samples the density field in global cell coordinates, skips locked cells and places linked instances at cell centers. If the layer has a saved elevation recipe, the brush uses its frequency, offset, octaves and Z slice with the chosen seed. One Undo removes the stroke. Painting the same area again keeps existing instances and their hand edits. The CLI/MCP command `tiles.scatter-prefabs` accepts the same parameters and supports dry run. Each stroke covers up to 4,096 cells and creates up to 256 instances.

To reuse a section of a layer, enter a new `.aestamp` path under `assets/` in Navigation & AI, click **Capture rectangle as stamp** and drag over the cells. The first cell sets the pivot. Empty cells leave the destination untouched. Choose a transform and **Place stamp in Scene View**, then click the destination pivot. Undo restores the whole placement. The commands `tiles.capture-stamp` and `tiles.place-stamp` also support dry run.

For a multi-layer stamp, pass `--layers` with a JSON object mapping each source layer name to a distinct destination node. To capture several layers on one grid, select them together in the hierarchy before dragging. For placement, select the destinations by their saved layer names. The capture command accepts additional named source nodes through `--layers`.

Use **Edit terrain labels** to set the center, four edges and four corners of the base tile or its selected alternative. A value of `-1` leaves that label empty. The editor can add a collider measuring one world unit on each side. For animated tiles, choose the tile and duration in milliseconds for each frame.

Use [Tilemap2D](ref:tiles.Tilemap2D) and [TilemapCollider2D](ref:tiles.TilemapCollider2D) to build sparse 32x32 chunked 2D levels with orthogonal or diamond-isometric projection, per-tile animations, merged collision shapes, pathfinding, and deterministic procedural generation.

Adjacent solid rectangles with matching surface properties can merge within a chunk. Sloped or diamond-shaped tiles retain their polygon outline. An open contour keeps its point order after the tile transform. Disabling the tilemap collider removes its contours from shape queries.

A tile alternative can override the layer material. A Lit material uses the current animation frame’s normal and emission maps. A map assigned directly to the material takes precedence over the tile map. Atlas-backed tile maps use the same source rectangle as the color frame. Flips and diagonal transforms apply around the cell, including on rectangular grids and rotated layers.

Use the CLI/MCP command `tiles.preflight-tiled` with a project-relative `file` to inspect a map before editing. It reads external TSX and TSJ tilesets, resolves each image relative to its owning file, and reports dependencies, layer bounds and import losses. Group offsets add, opacities multiply, and hidden groups hide their descendants. Object references retain the original Tiled object ID. The Go entry point is `tiles.ImportTiledFile(files, name, resolveImage)`.

Preflight reports Tiled object templates by object ID and template path. The object keeps fields explicitly present on its instance. Template defaults and template collision shapes require manual authoring. Duplicate local tile IDs and zero-duration animation frames are import errors.

Tiled and LDtk layer imports also merge appearance. A pixel offset is converted using the destination cell size on each axis. For example, a 4-pixel offset in an 8-pixel-wide source cell moves a layer with 2-unit cells by 1 unit. Tiled group offsets, tint and opacity carry through to child layers. Hidden layers import with zero opacity, so their collision stays active. Preview lists property changes and conflicts alongside cell changes. Undo restores both together.

To import cells into an existing Tilemap2D, open **Navigation & AI**, enter the project-relative map path and numeric source layer ID, then preview or apply. For a map with one tileset, the destination defaults to the component’s primary TileSet. Within each mapped set, Tiled local ID `n` corresponds to AEGO TileID `n+1`. The destination must contain every tile used by the layer.


To create a destination TileSet from the source artwork, run `aego tiles import-tiled-tileset assets/bank.aetileset --map=maps/floor.tmj --key=external:sets/bank.tsx`. The new editable asset keeps atlas regions, sparse local tile IDs, animation frame durations, and rectangle, polygon and polyline collision contours in tile pixels. Unsupported collision shapes appear in the import notes. A missing image prevents asset creation.

For several tilesets, read `tilesetKeys` from `tiles.preflight-tiled`. Create a JSON file such as `{"external:sets/bank.tsx":"assets/stone.aetileset","embedded:bridge":"assets/wood.aetileset"}`. Enter its project-relative path in **TileSet mapping file** or pass `--mapping=maps/tilesets.json`. After saving the scene, subsequent imports reuse the saved asset IDs without the mapping file. Reordering tilesets and changing firstgid preserve painted references. Scene and prefab imports include every TileSet used by a cell in their asset dependencies.

The scene stores the previous imported cells. On reimport, edits confined to the scene survive. A conflicting change blocks the entire merge. Undo restores both cells and their import baseline. Use `aego tiles import-tiled-layer scenes/main.aescene Ground --map=maps/floor.tmj --layer-id=7 --dry-run --json` to see each conflict and its three cell values. Omit `--dry-run` to apply. Layer names and firstgid may change between imports. Map paths and tileset source identities must still match. The interactive cell merge accepts up to 262,144 occupied cells and 4,096 chunks per input layer, with a 16 MiB saved baseline.

TMX import preserves the layer offset, visibility and opacity, negative chunk coordinates, and unequal frame durations. A tile in an image collection can animate to another tile declared later in the file. Finite layers and individual source chunks accept up to 16,777,216 cells each. Their payload must match the declared dimensions.

Use `aego tiles preflight-ldtk maps/world.ldtk --json` to list external levels, their IntGrids and dependencies, including warnings for baked rules or missing images. LDtk import keeps the layer instance identifier, visibility and opacity. Its `TilesetAssets` lookup connects each source tileset UID to the asset referenced by imported cells. External levels need a reader for the referenced `.ldtkl` file. A conflicting level IID stops the import. Each project import accepts up to 256 MiB of map, external level and tileset source files in total. For multi-world projects, each level also reports its parent world name and IID.

To merge a layer into the selected Tilemap2D, open Navigation & AI, enter the project path, level IID and layer instance IID, then preview or import. The CLI equivalent is `aego tiles import-ldtk-layer scenes/ground.aescene Ground --map=maps/world.ldtk --level-iid=west --layer-iid=floor --dry-run`. Use the actual IIDs from preflight and omit `--dry-run` to apply. Visual tiles use the destination TileSet with TileID equal to the source tile index plus one. A logical-only IntGrid needs no TileSet. Visual and logical changes share one Undo step. Reimport compares the saved baseline with the source and the current document, preserving independent edits and reporting conflicts before applying either field.

Create the matching TileSet with `aego tiles import-ldtk-tileset assets/floor.aetileset --map=maps/world.ldtk --uid=7`. Preflight lists each layer’s source tileset UID. Import the referenced atlas image into the project first. Stacked and off-grid placements produce a diagnostic before any cell changes.

## Grid and chunks

Each layer is a node with a [Tilemap2D](ref:tiles.Tilemap2D) component. Cells are addressed by signed integer coordinates using mathematical floor division into 32x32 sparse chunks, so negative coordinates work seamlessly across the origin.

In the aqueduct example, choose Limestone in the Tileset picker, focus the Game View and press B. The new keystone uses limestone. Cells painted earlier retain their original TileSet references. Switch Filter between nearest and linear to compare individual stone edges. The turquoise gauge crosses the masonry so you can see which surface draws in front when you change Sort Origin.

When a layer is saved, each chunk records its used tile references in row-major cell order. Painting, erasing and baking the same final tiles and transforms produce identical chunk bytes. Existing version 1 chunks remain readable.

- `chunkBatch` — groups static and animated cells by chunk, atlas, material, and render pass.
- `depthY` — sorts tall walls, trees, and isometric props together with characters using sortOrigin as the vertical foot anchor.

## Authored geometry and splines

Use [PolygonMesh2D](ref:tiles.PolygonMesh2D) for concave or convex 2D level contours with stable vertex identifiers and automatic convex collision decomposition. Use [SplineMesh2D](ref:tiles.SplineMesh2D) to extrude roads, bridges, and organic platforms along a cubic Bezier curve with matching collision quads.

In the polygon Try, change a vertex color to see it blend across the adjacent triangles. Press X to split the edge starting at vertex 1. In a script, `SplitEdge(startVertexID, fraction)` returns the new stable ID and interpolates the position, UV and color. The fraction must be greater than zero and less than one. In the spline Try, change Width and Miter Limit to see how the sides meet at the bend. Generate Collision controls the contours exposed to shape consumers.

Spline width is measured across the strip. At a corner, Miter Limit caps the distance from the centerline to the join in units of half the width. The first and last cross-sections of a closed strip share positions and collision edges. A curve can produce up to 65,536 samples including the last endpoint. Reduce subdivisions or split the path if it exceeds this budget.

## Multi-level worlds and streaming

Connect scenes with [Portal2D](ref:tiles.Portal2D) and [SpawnPoint2D](ref:tiles.SpawnPoint2D), mount nested levels via [SceneInstance](ref:tiles.SceneInstance), and stream adjacent areas with load/unload hysteresis using [StreamingArea2D](ref:tiles.StreamingArea2D). Repeated requests with the same instance, scene, parent, placement and activation tick share a single preparation. Changing any of those request parameters replaces the pending request. A late result from the previous read is discarded. Visited level diffs preserve modified tiles and destroyed nodes across unload/reload and savegames.

To reach a room in the current scene, set the portal’s Target Instance to the placement name and Target Spawn to a spawn inside that room. If the room is unloaded, the portal requests preparation before moving the player. Two copies can use the same spawn name. Set Target Scene to require a matching source asset. A missing or ambiguous spawn leaves the player in place. The fade transition reveals the destination over 0.35 seconds of unscaled time. Choose none for a cut. A Go host can register a tiles.PortalTransitionHook with tiles.PortalTransitionService for named custom transitions.

### Stream a region as the player approaches

Place a `StreamingArea2D` node where the region belongs. Assign its scene to `TargetScene` and give the placement a unique `TargetInstance`. A 32-digit hexadecimal instance ID can be used to look up the same placement after a reload. Set `Bounds` in the area node’s local coordinates. The area loads when a player enters the bounds expanded by `LoadMargin`. It unloads after every target leaves the larger `UnloadMargin` boundary. Enable `KeepLoaded` to keep a visited area resident. A node named `Player` or tagged `Player` or `StreamTarget` counts as a target. Tag a camera `StreamTarget` to stream around it.

In the Top-down example, press F5 to save into the quick slot. Travel to another region, then press F9 to restore the hero’s position. Return to a previously unloaded region to see its saved tile edits and disabled markings.

Streamed levels keep persistent component fields, `@persist` script fields and values written by `OnSave`. On return, scripts can read these values in `OnLoad` after `Ready`. Prefabs spawned beneath a region keep their persistent IDs, parent links and local transforms, including nested spawns. For a one-time generator, save a completion flag: the copper field in the west cache leaves harvested cells empty on return.

Open the Top-down project and walk through the four colored floor markings. Each marking belongs to a separate scene. On a return visit, the level service restores authored node transforms, enabled flags, destroyed nodes, changed tile chunks, IntGrid values and manually locked cells. When an older save restores a newly loaded scene, its authored IntGrid and lock settings apply. Disabling a streaming area unloads its region, including nested instances. Pending reads for children are cancelled. Nested instances retain their own visited state when loaded again. Prepared scene reads run on workers, with up to four outstanding region requests and a 32 MiB limit per scene artifact. An overdue read holds simulation at the tick boundary while rendering continues.

### Bake terrain from an IntGrid

Select a tilemap with a primary TileSet and logical IntGrid cells. Add entries to `Terrain Patterns` in the Inspector. Each entry specifies the logical value, the required and forbidden neighbor masks, and the output TileID. Neighbor bits run clockwise from north (1) to northwest (128). A bit is set when the neighbor has the same logical value. The first matching entry wins. Put a zero-mask entry last to provide a fallback for that value.

Click **Bake IntGrid Terrain** in Navigation & AI. A missing pattern reports the first affected cell and its mask. A conflicting painted cell stops the bake. Lock it to preserve the tile or clear it to accept the rule. A successful bake is one Undo step.

## Navigation and procedural baking

During play, agents in one world share up to 32 path queries and 2,048 A* expansions per fixed tick. Each tick starts with the next character in turn. A request that is waiting for its turn reports `Queued`. A partial route lets the character move toward an intermediate point before asking for the next segment.

Attach [NavAgent2D](ref:tiles.NavAgent2D) to autonomous characters to follow bounded A* paths over the tile navigation grid. The separate Go NavMesh2D query accepts convex walkable polygons and explicit portal segments. Bake for the largest character radius required by the query. Portal coordinates describe the physical opening in world units. Both ends reserve the baked radius, and an opening no wider than the character diameter is closed.

For a standalone grid, pass a grid specification from `go.akarpov.ru/aego/core/grid2d` and inclusive cell bounds to `grid.NewNavGrid2D` from `go.akarpov.ru/aego/modules/navigation/grid`. Set walkability, cost and tags with `SetCell`. An unset cell is blocked. The tile adapter treats empty cells as walkable and looks up the exact alternative for occupied cells.

Use `BeginPath` and `Step` for a fixed expansion allowance per tick. A pending search retains its frontier and returns `Running` until it can finish. `Clone` copies that frontier for rewind. Changing an obstacle or the loaded bounds invalidates outstanding requests. Set `PreserveWeight` to keep the A* route on low-cost terrain. Otherwise smoothing may cross more expensive cells while respecting clearance. `TotalCost` is the cost before smoothing.

Go code can bake world-space outlines with `mesh.BakeNavMesh2D` from `go.akarpov.ru/aego/modules/navigation/mesh` and configure a query with `navigation2d.DefaultQueryProfile()` from `go.akarpov.ru/aego/contracts/navigation2d`. Call `BeginPath` and `Step` with a polygon expansion budget to spread work across simulation ticks.

For a polygon patrol, tag the parent node `NavMesh`. Put the character and the walkable PolygonMesh2D nodes directly beneath it. A concave floor is triangulated at bake time. Two floors connect along a complete matching edge. Leave floor gaps around obstacles. Moving or disabling a floor invalidates existing routes. Select the group in Navigation & AI to test world-space start and goal coordinates. Automation exposes the same query through `tiles.query-mesh`. In the top-down east cache, the copper carrier follows the U-shaped walkway to the loading dock. Each group supports up to 256 convex regions after triangulation with up to 64 vertices each.

For long polygon routes in Go, start a request with `mesh.BeginPath(requestID, generation, start, goal, profile)`. On each fixed tick call `query.Step(remainingExpansions, dst)` and subtract the returned `Expansions` from the tick budget. A zero allowance leaves a queued request pending. Use `query.Cancel()` to abandon it. A geometry revision change returns `Stale`. In-game agents share their tick allowance and retain pending frontiers on both grid and mesh routes.

In Go, close a region with `SetRegionEnabled(id, false)`. Use `SetPortalEnabled(region, index, false)` to close a single opening in both directions. Other openings between those regions stay available. Changing availability increments the mesh revision so a following character can replan.

Use the Navigation & AI editor panel to test path queries or bake deterministic cellular caves into a tilemap layer as a single Undo step. Enter the start and goal in world coordinates in Test Path Query. The radius also uses world units. Moving or scaling the tilemap affects the query in the editor and in play. The cave generator tracks the walls it placed on the layer. Changing the seed, region size or wall tile replaces those walls while keeping hand-painted tiles, erased walls and locks.

In Navigation & AI, enter two cell coordinates and an IntGrid value, then click **Paint Terrain Line**. Use `tiles.paint-terrain` with the first and last cell coordinates (`--from-x`, `--from-y`, `--to-x`, `--to-y`) and an IntGrid `--value`. Zero erases terrain. Assign a TileSet and terrain patterns to the target layer first. A stroke may cross chunk boundaries. One Undo restores the IntGrid, adjacent visual tiles and generator ownership together.

To pick coordinates with the mouse, choose **Test path in Scene View** or **Paint terrain line in Scene View**. Press at the first position and release at the last position. The terrain tool converts both positions through the active layer’s transform and grid. Press Esc to cancel the preview.

The automation command `tiles.query-path` takes integer cell coordinates for its start and goal. It samples their centers, applies the tilemap transform and returns world-space waypoints. Radius is in world units. Walkability and movement cost come from the placed TileSet alternative. Pass `--mask 2` to limit tagged cells to those with the second tag bit.

To set up a patrol, place the character on an empty cell inside the bounds of the first enabled, populated tilemap.

Occupied cells block its path unless the placed tile alternative has `navWalkable=true`. Set `navCost` to a positive movement cost (for example, 0.25 for a road or 3 for mud). Zero uses the default cost of 1. Use `navTags` to limit which characters can cross. The entire clearance footprint must fit the allowed terrain and loaded bounds.

Set `PatrolOffset` to the displacement from the starting position to the far marker in world units. Set `Speed` in world units per second. For a character without a movement component, enable `DirectTransform`. For a streamed character the grid belongs to its level instance.

In Top-down, the north relay drone goes around the wall. Watch the east relay drone cross the marked tile in the wall; disabling walkability on Relay crossing closes the only route. In the component example the character walks around the wall and returns to its starting marker.

In the Top-down example, enter the west cache to see copper deposits inside its survey frame. The region samples the Deposits noise profile at the centers of 16 × 8 cells. Change its seed or frequency and restart Play to compare layouts. Leaving and returning with the same profile reproduces the pattern.

In Aego Script, call `MoveTo(goal)` with a world position to take control of the patrol. Read `PathStatus()` during travel. Draw the route by reading `WaypointAt(i)` for indices from zero through `WaypointCount() - 1`. An index outside this interval raises a script diagnostic. Subscribe to `Arrived`, `Blocked` and `Failed` to distinguish reaching the goal, stalling during movement and path query failure. Both `Stop()` and `Cancel()` release movement.

## Scripting tilemaps

Import [aego/tiles](ref:aego/tiles) in Aego Script to inspect or mutate cells at fixed simulation boundaries:

```aes check
package demo

import "aego/tiles"

script DigController {
	func FixedUpdate(dt float) {
		cell := tiles.WorldToCell(node, Vec2{2, 3})
		id := tiles.GetTile(node, int(cell.X), int(cell.Y))
		if id != 0 {
			tiles.SetCell(node, int(cell.X), int(cell.Y), 0, 0)
		}
	}
}
```

---
id: aego/tiles
---

The `aego/tiles` module reads and mutates [Tilemap2D](ref:tiles.Tilemap2D) cells and converts between world positions and grid coordinates.

```aes run
package demo

import (
	"aego/log"
	"aego/tiles"
)

script Probe {
	var target NodeRef

	func Ready() {
		if target != nil {
			tiles.HasTag(target, 0, 0, "solid")
		}
		log.Info("tiles ready")
	}
}
```

## Exporting a baked level

Save the target scene after Bake. A release export places the scene, NoiseProfile and TileSet in the archive named in `data/manifest.aetext`. The saved profile and the baked recipe can have different seeds if the preview used unsaved edits. The recipe keeps the seed that produced the visible tiles. Native players read archive entries on demand. Web players download the archive at startup.

In Play, a Tilemap Collider registers the tile's convex faces and chains with the physics world. Set the collision layer, mask, friction and restitution on the component. A tile alternative can override these with `physicsLayer`, `physicsMask`, `friction` and `restitution` in the TileSet source. An explicit zero is preserved. The tile mask further restricts the component mask. One Way exposes the outward-facing platform edges. Use Occluders sends the alternative's authored shadow contours to 2D lighting. Raycasts report the owning tilemap node.

For a placed child scene, set SceneInstance.Scene and an Instance ID. Eager loads it on entry. On Demand responds to RequestLoad and RequestUnload. A Streamed placement uses a StreamingArea2D with the same Target Instance in the enclosing scene. Multiple areas can request the same placement. The loader keeps its parent transform and waits for the scheduled simulation boundary before activation. The foundry approach in the platformer streams the gallery scenery before the player crosses the portal.

Select an object group by its numeric Tiled layer ID, or an LDtk entity layer by its level and layer IIDs. Preview lists additions, updates, removals and conflicting source IDs. Apply creates child nodes under the selected Tilemap2D. Rectangles and polygons produce editable PolygonMesh2D vertices, lines produce SplineMesh2D control points and point objects produce named nodes. A tile object keeps its mapped TileSet, tile ID, alignment and flip flags in a one-cell tilemap. LDtk entities keep their pivot relative to their bounds.

One Undo restores the children and their import baseline together. The baseline records typed source properties and references to nodes in the current layer or a uniquely matched, previously imported layer of the same project. Unresolved and ambiguous references appear in the preview. Isometric object coordinates share the origin of the destination grid.

When baking an elevation mask for a streamed scene, enable **Regenerate when the region loads** to store a version 3 recipe on the selected layer. Preparation samples the saved cell-center crop and merges the mask with the layer’s locked and hand-edited cells before activation. A region can generate up to 1,048,576 cells across its layers. The west cache in the top-down example uses `tiles.GetIntGrid(node, x, y)` to expose copper on high ground. Version 1 and 2 recipes keep their baked grids.

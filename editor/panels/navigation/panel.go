package navigation

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/ui/widgets"
)

const (
	ID   = "navigation"
	Icon = "view.minimap"
)

type LayerInfo struct {
	Name      string
	Mesh      bool
	HasBounds bool
	MinX      int32
	MinY      int32
	MaxX      int32
	MaxY      int32
	Revision  uint64
}

type QueryResult struct {
	Status     string
	Waypoints  int
	TotalCost  float32
	Expansions int
	Reason     string
}

type Deps struct {
	Stamp            func(path string, capture bool, transform uint8) error
	Prefabs          func() []string
	Scatter          func(string, int64, float32, int32) error
	PickLine         func(func(mathx.Vec2, mathx.Vec2) error)
	SceneTerrainLine func(value int32) error
	ImportLDtk       func(file, level, layer string, apply bool) (string, error)
	ImportTiled      func(file string, layerID int, mapping string, apply bool) (string, error)
	ActiveLayer      func() (LayerInfo, bool)
	QueryPath        func(start, goal mathx.Vec2, radius float32) (QueryResult, bool)
	PaintTerrain     func(fromX, fromY, toX, toY, value int32) error
	BakeTerrain      func() error
	BakeCave         func(seed int64, size int32, wallTile uint32) error
	GenIcon          string
}

type Panel struct {
	stampPath                                        string
	stampTransform                                   int32
	scatterPrefab                                    string
	scatterSpacing                                   int32
	scatterRate                                      float32
	ldtkFile, ldtkLevel, ldtkLayer, ldtkStatus       string
	tiledPath, tiledLayer, tiledMapping, tiledStatus string
	Deps                                             Deps
	start                                            mathx.Vec2
	goal                                             mathx.Vec2
	radius                                           float32
	lastResult                                       *QueryResult
	seed                                             string
	genSize                                          float32
	wallTile                                         string
	genErr                                           string
	terrainFrom                                      string
	terrainTo                                        string
	terrainValue                                     string
}

func New(d Deps) *Panel {
	return &Panel{
		stampPath: "assets/placement.aestamp", scatterSpacing: 1, scatterRate: .35, Deps: d, tiledLayer: "1",
		goal:         mathx.V2(8, 8),
		radius:       0.4,
		seed:         "1",
		genSize:      32,
		wallTile:     "1",
		terrainFrom:  "0, 0",
		terrainTo:    "1, 0",
		terrainValue: "1",
	}
}

func (p *Panel) ID() string { return ID }

func (p *Panel) Title() string {
	return i18n.Tr("editor.navigation.title", "Navigation & AI")
}

func (p *Panel) Draw(f *services.Frame, _ mathx.Rect) {
	ui := f.UI
	widgets.HeaderIcon(ui, Icon, i18n.Tr("editor.navigation.tools", "Pathfinding and behaviors"), false)
	if p.radius <= 0 {
		p.radius = 0.4
		p.goal = mathx.V2(8, 8)
		p.seed = "1"
		p.genSize = 32
		p.wallTile = "1"
	}

	if p.Deps.ActiveLayer == nil {
		widgets.LabelWrapped(ui, i18n.Tr("editor.navigation.unavailable", "Select or add a Tilemap 2D layer to test NavGrid2D path queries and procedural generation."), true)
		return
	}
	info, ok := p.Deps.ActiveLayer()
	if !ok {
		widgets.LabelWrapped(ui, i18n.Tr("editor.navigation.unavailable", "Select or add a Tilemap 2D layer to test NavGrid2D path queries and procedural generation."), true)
		return
	}

	if info.Mesh {
		widgets.Labelf(ui, i18n.Tr("editor.navigation.active_mesh", "Navigation mesh: %s"), info.Name)
	} else if info.HasBounds {
		widgets.Labelf(ui, i18n.Tr("editor.navigation.active_bounds", "Active Layer: %s · Bounds (%d,%d)..(%d,%d) · Rev %d"),
			info.Name, info.MinX, info.MinY, info.MaxX, info.MaxY, info.Revision)
	} else {
		widgets.Labelf(ui, i18n.Tr("editor.navigation.active_empty", "Active Layer: %s · Empty · Rev %d"), info.Name, info.Revision)
	}

	widgets.DragFloat(ui, ui.ID("nav-sx"), i18n.Tr("editor.navigation.start_x", "Start X"), &p.start.X, 0.5)
	widgets.DragFloat(ui, ui.ID("nav-sy"), i18n.Tr("editor.navigation.start_y", "Start Y"), &p.start.Y, 0.5)
	widgets.DragFloat(ui, ui.ID("nav-gx"), i18n.Tr("editor.navigation.goal_x", "Goal X"), &p.goal.X, 0.5)
	widgets.DragFloat(ui, ui.ID("nav-gy"), i18n.Tr("editor.navigation.goal_y", "Goal Y"), &p.goal.Y, 0.5)
	widgets.DragFloat(ui, ui.ID("nav-rad"), i18n.Tr("editor.navigation.radius", "Clearance Radius"), &p.radius, 0.05)
	p.radius = mathx.Clamp(p.radius, 0.05, 4.0)

	if p.Deps.QueryPath != nil && widgets.Button(ui, i18n.Tr("editor.navigation.test_path", "Test Path Query")) {
		if res, ok := p.Deps.QueryPath(p.start, p.goal, p.radius); ok {
			p.lastResult = &res
		}
	}

	if p.Deps.PickLine != nil && p.Deps.QueryPath != nil && widgets.Button(ui, i18n.Tr("editor.navigation.scene_path", "Test path in Scene View")) {
		p.Deps.PickLine(func(start, goal mathx.Vec2) error {
			p.start, p.goal = start, goal
			res, ok := p.Deps.QueryPath(start, goal, p.radius)
			if !ok {
				return errors.New(i18n.Tr("editor.navigation.target_changed", "The navigation target changed."))
			}
			p.lastResult = &res
			return nil
		})
	}

	if res := p.lastResult; res != nil {
		widgets.Labelf(ui, i18n.Tr("editor.navigation.result", "Status: %s · Waypoints: %d · Cost: %.2f · Expansions: %d"),
			res.Status, res.Waypoints, res.TotalCost, res.Expansions)
		if res.Reason != "" {
			widgets.LabelDim(ui, res.Reason)
		}
	}

	if info.Mesh {
		return
	}
	widgets.Separator(ui)
	genIcon := p.Deps.GenIcon
	if genIcon == "" {
		genIcon = Icon
	}
	widgets.HeaderIcon(ui, genIcon, i18n.Tr("editor.navigation.pcg", "Procedural Level Bake"), false)
	widgets.Label(ui, i18n.Tr("editor.noise.seed", "Seed"))
	widgets.TextField(ui, ui.ID("pcg-seed"), &p.seed)
	widgets.DragFloat(ui, ui.ID("pcg-size"), i18n.Tr("editor.navigation.size", "Region Size"), &p.genSize, 1)
	p.genSize = mathx.Clamp(p.genSize, 8, 128)
	widgets.Label(ui, i18n.Tr("editor.navigation.wall_tile", "Wall TileID"))
	widgets.TextField(ui, ui.ID("pcg-tile"), &p.wallTile)

	if p.Deps.BakeCave != nil && widgets.Button(ui, i18n.Tr("editor.navigation.bake", "Bake Cellular Cave to Scene")) {
		p.genErr = ""
		if err := p.bake(); err != nil {
			p.genErr = err.Error()
		}
	}
	if p.Deps.Scatter != nil && p.Deps.Prefabs != nil {
		options := p.Deps.Prefabs()
		if len(options) > 0 {
			i := max(0, slices.Index(options, p.scatterPrefab))
			widgets.Combo(ui, ui.ID("scatter-prefab"), widgets.Field(ui, i18n.Tr("editor.navigation.scatter_source", "Placement prefab")), &i, options, false)
			p.scatterPrefab = options[i]
			widgets.DragFloat(ui, ui.ID("scatter-rate"), i18n.Tr("editor.navigation.scatter_rate", "Density multiplier"), &p.scatterRate, .01)
			p.scatterRate = mathx.Clamp(p.scatterRate, 0, 1)
			widgets.DragInt(ui, ui.ID("scatter-spacing"), i18n.Tr("editor.navigation.scatter_spacing", "Spacing (cells)"), &p.scatterSpacing)
			p.scatterSpacing = max(1, p.scatterSpacing)
			if widgets.Button(ui, i18n.Tr("editor.navigation.scatter", "Scatter prefabs in Scene View")) {
				seed, err := strconv.ParseInt(p.seed, 10, 64)
				if err == nil {
					err = p.Deps.Scatter(p.scatterPrefab, seed, p.scatterRate, p.scatterSpacing)
				}
				p.genErr = ""
				if err != nil {
					p.genErr = err.Error()
				}
			}
		}
	}

	if p.Deps.BakeTerrain != nil && widgets.Button(ui, i18n.Tr("editor.navigation.bake_terrain", "Bake IntGrid Terrain")) {
		p.genErr = ""
		if err := p.Deps.BakeTerrain(); err != nil {
			p.genErr = err.Error()
		}
	}
	if p.Deps.PaintTerrain != nil {
		widgets.Separator(ui)
		widgets.Label(ui, i18n.Tr("editor.navigation.terrain_from", "First terrain cell (x, y)"))
		widgets.TextField(ui, ui.ID("terrain-from"), &p.terrainFrom)
		widgets.Label(ui, i18n.Tr("editor.navigation.terrain_to", "Last terrain cell (x, y)"))
		widgets.TextField(ui, ui.ID("terrain-to"), &p.terrainTo)
		widgets.Label(ui, i18n.Tr("editor.navigation.terrain_value", "IntGrid value (0 erases)"))
		widgets.TextField(ui, ui.ID("terrain-value"), &p.terrainValue)
		if p.Deps.SceneTerrainLine != nil && widgets.Button(ui, i18n.Tr("editor.navigation.scene_paint", "Paint terrain line in Scene View")) {
			value, err := strconv.ParseInt(strings.TrimSpace(p.terrainValue), 10, 32)
			if err == nil {
				err = p.Deps.SceneTerrainLine(int32(value))
			}
			p.genErr = ""
			if err != nil {
				p.genErr = err.Error()
			}
		}
		if widgets.Button(ui, i18n.Tr("editor.navigation.paint_terrain", "Paint Terrain Line")) {
			p.genErr = ""
			if err := p.paintTerrain(); err != nil {
				p.genErr = err.Error()
			}
		}
	}
	if p.Deps.Stamp != nil {
		widgets.Separator(ui)
		widgets.Label(ui, i18n.Tr("editor.navigation.stamp_path", "Stamp file (.aestamp)"))
		widgets.TextField(ui, ui.ID("stamp-path"), &p.stampPath)
		variants := []string{"0°", "↔", "↕", "180°", "↗↙", "90°", "270°", "↖↘"}
		i := int(p.stampTransform)
		widgets.Combo(ui, ui.ID("stamp-transform"), widgets.Field(ui, i18n.Tr("editor.navigation.stamp_transform", "Stamp transform")), &i, variants, false)
		p.stampTransform = int32(i)
		capture := widgets.Button(ui, i18n.Tr("editor.navigation.stamp_capture", "Capture rectangle as stamp"))
		place := widgets.Button(ui, i18n.Tr("editor.navigation.stamp_place", "Place stamp in Scene View"))
		if capture || place {
			p.genErr = ""
			if err := p.Deps.Stamp(strings.TrimSpace(p.stampPath), capture, uint8(i)); err != nil {
				p.genErr = err.Error()
			}
		}
	}
	if p.Deps.ImportTiled != nil {
		widgets.Separator(ui)
		widgets.Label(ui, i18n.Tr("editor.navigation.tiled_source", "Tiled map (project-relative path)"))
		if changed, _ := widgets.TextField(ui, ui.ID("tiled-map"), &p.tiledPath); changed {
			p.tiledStatus = ""
		}
		widgets.Label(ui, i18n.Tr("editor.navigation.tiled_id", "Source layer ID"))
		if changed, _ := widgets.TextField(ui, ui.ID("tiled-layer"), &p.tiledLayer); changed {
			p.tiledStatus = ""
		}
		widgets.Label(ui, i18n.Tr("editor.navigation.tiled_mapping", "TileSet mapping file (optional)"))
		if changed, _ := widgets.TextField(ui, ui.ID("tiled-mapping"), &p.tiledMapping); changed {
			p.tiledStatus = ""
		}
		preview := widgets.Button(ui, i18n.Tr("editor.navigation.tiled_preview", "Preview cell changes"))
		apply := widgets.Button(ui, i18n.Tr("editor.navigation.tiled_apply", "Import cells into active layer"))
		if preview || apply {
			id, err := strconv.ParseInt(strings.TrimSpace(p.tiledLayer), 10, 32)
			if err != nil || id < 1 {
				p.tiledStatus = i18n.Tr("editor.navigation.tiled_invalid", "Enter a positive Tiled layer ID.")
			} else {
				status, err := p.Deps.ImportTiled(strings.TrimSpace(p.tiledPath), int(id), strings.TrimSpace(p.tiledMapping), apply)
				if err != nil {
					p.tiledStatus = err.Error()
				} else {
					p.tiledStatus = status
				}
			}
		}
		if p.tiledStatus != "" {
			widgets.LabelWrapped(ui, p.tiledStatus, true)
		}
	}
	if p.Deps.ImportLDtk != nil {
		widgets.Separator(ui)
		for _, field := range []struct {
			key, label string
			value      *string
		}{{"ldtk_file", i18n.Tr("editor.navigation.ldtk_file", "LDtk project path"), &p.ldtkFile}, {"ldtk_level", i18n.Tr("editor.navigation.ldtk_level", "Level IID"), &p.ldtkLevel}, {"ldtk_layer", i18n.Tr("editor.navigation.ldtk_layer", "Layer instance IID"), &p.ldtkLayer}} {
			widgets.Label(ui, field.label)
			if changed, _ := widgets.TextField(ui, ui.ID(field.key), field.value); changed {
				p.ldtkStatus = ""
			}
		}
		preview := widgets.Button(ui, i18n.Tr("editor.navigation.ldtk_preview", "Preview LDtk changes"))
		apply := widgets.Button(ui, i18n.Tr("editor.navigation.ldtk_apply", "Import LDtk layer"))
		if preview || apply {
			msg, err := p.Deps.ImportLDtk(strings.TrimSpace(p.ldtkFile), strings.TrimSpace(p.ldtkLevel), strings.TrimSpace(p.ldtkLayer), apply)
			p.ldtkStatus = msg
			if err != nil {
				p.ldtkStatus = err.Error()
			}
		}
		if p.ldtkStatus != "" {
			widgets.LabelWrapped(ui, p.ldtkStatus, true)
		}
	}
	if p.genErr != "" {
		widgets.LabelWrapped(ui, p.genErr, true)
	}
}

func (p *Panel) bake() error {
	seed, err := strconv.ParseInt(p.seed, 10, 64)
	if err != nil {
		return errors.New(i18n.Tr("editor.navigation.invalid_seed", "Enter a signed 64-bit seed."))
	}
	tile, err := strconv.ParseUint(p.wallTile, 10, 32)
	if err != nil || tile == 0 {
		return errors.New(i18n.Tr("editor.navigation.invalid_tile", "Enter a TileID between 1 and 4294967295."))
	}
	return p.Deps.BakeCave(seed, int32(p.genSize), uint32(tile))
}

func (p *Panel) paintTerrain() error {
	parseCell := func(text string) (int32, int32, bool) {
		x, y, ok := strings.Cut(text, ",")
		a, errX := strconv.ParseInt(strings.TrimSpace(x), 10, 32)
		b, errY := strconv.ParseInt(strings.TrimSpace(y), 10, 32)
		return int32(a), int32(b), ok && errX == nil && errY == nil
	}
	fx, fy, fromOK := parseCell(p.terrainFrom)
	tx, ty, toOK := parseCell(p.terrainTo)
	value, err := strconv.ParseInt(strings.TrimSpace(p.terrainValue), 10, 32)
	if !fromOK || !toOK || err != nil {
		return errors.New(i18n.Tr("editor.navigation.invalid_terrain_line", "Enter each cell as x, y and use signed 32-bit integers for coordinates and value."))
	}
	return p.Deps.PaintTerrain(fx, fy, tx, ty, int32(value))
}

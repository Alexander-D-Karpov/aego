package shell

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/assetops"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/modules/tiles/authoring"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type atlasSlice struct {
	width, height, margin, spacing int64
}

func (s atlasSlice) grid(w, h int64) (int64, int64) {
	if s.width < 1 || s.width > 4096 || s.height < 1 || s.height > 4096 || s.margin < 0 || s.margin > 65535 || s.spacing < 0 || s.spacing > 65535 || w > 65535 || h > 65535 || w-2*s.margin < s.width || h-2*s.margin < s.height {
		return 0, 0
	}
	return (w - 2*s.margin + s.spacing) / (s.width + s.spacing), (h - 2*s.margin + s.spacing) / (s.height + s.spacing)
}

// Keep authored metadata and stable IDs when the same sheet is sliced again.
func (s atlasSlice) apply(set *asset.TileSetDoc, source ids.AssetID, w, h int64) (bool, error) {
	cols, rows := s.grid(w, h)
	count := cols * rows
	if source.IsZero() || count == 0 || count > 4096 {
		return false, errors.New(i18n.Tr("editor.tiles.slice_budget", "Choose an image area with 1 to 4096 complete tiles."))
	}
	seen := map[[4]int32]bool{}
	for _, tile := range set.Tiles {
		if tile.Base.Sprite == source {
			seen[tile.Base.Region] = true
		}
	}
	var added []asset.TileDef
	next := uint64(set.NextTileID)
	for y := range rows {
		for x := range cols {
			region := [4]int32{int32(s.margin + x*(s.width+s.spacing)), int32(s.margin + y*(s.height+s.spacing)), int32(s.width), int32(s.height)}
			if seen[region] {
				continue
			}
			for next > 0 && next <= 0xffffffff && set.Remap[asset.TileID(next)] != 0 {
				next++
			}
			if next == 0 || next >= 0xffffffff || len(set.Tiles)+len(added) >= asset.MaxTilesPerSet {
				return false, errors.New(i18n.Tr("editor.tiles.slice_limit", "The tile set has reached its tile or ID limit."))
			}
			added = append(added, asset.TileDef{ID: asset.TileID(next), Base: asset.TileAlternative{Sprite: source, Region: region, Name: fmt.Sprintf("%d, %d", x, y), Weight: 1, Terrain: asset.EmptyTerrainPeering()}})
			next++
		}
	}
	if len(added) == 0 {
		return false, nil
	}
	if !slices.Contains(set.Sources, source) {
		set.Sources = append(set.Sources, source)
	}
	set.NextTileID = asset.TileID(next)
	set.Tiles = append(set.Tiles, added...)
	return true, nil
}

func (a *App) openTileSetDocument(d *document.AssetDocument) error {
	if d.Source == nil {
		return a.ext.DocumentInspector()(d)
	}
	src := d.Source
	src.ExplicitSave = true
	src.ValidateSave = func(b []byte) error { _, err := asset.ParseTileSet(b, d.Path); return err }
	var set *asset.TileSetDoc
	var rev, assetRev uint64
	var loaded, listed bool
	var parseErr, editErr error
	var images []ids.AssetID
	var paths, names []string
	var filter string
	var selected ids.AssetID
	var tileID asset.TileID
	var layout atlasSlice
	var scroll, content float32
	var scrollbar widgets.ScrollState
	var frameIdx, variant int
	var showTerrain, erase bool
	tool := int(authoring.PaintFreehand)
	return a.ext.DocumentView(func(doc *document.AssetDocument) func(*services.Frame, mathx.Rect) {
		return func(f *services.Frame, area mathx.Rect) {
			ui := f.UI
			body := area
			body.W = max(0, body.W-ui.Theme.ScrollbarW-2)
			if ui.MouseOver(ui.ID("scroll"), body) {
				scroll -= ui.ScrollY(ui.Theme.RowHeight * 3)
			}
			scroll = mathx.Clamp(scroll, 0, max(0, content-body.H))
			ui.PushClip(body)
			start := body.Y - scroll
			ui.PushCursor(core.Cursor{X: body.X, Y: start, W: body.W, RowH: ui.Theme.RowHeight, Space: ui.Theme.Spacing, Pad: ui.Theme.Padding})
			defer func() {
				content = ui.Cursor().Y - start
				ui.PopCursor()
				ui.PopClip()
				widgets.ScrollBar(ui, ui.ID("bar"), mathx.Rect{X: body.X + body.W + 2, Y: body.Y, W: ui.Theme.ScrollbarW, H: body.H}, &scroll, content, body.H, &scrollbar)
			}()

			if !loaded || rev != src.Code.Rev() {
				rev = src.Code.Rev()
				set, parseErr = asset.ParseTileSet(src.Code.Bytes(), doc.Path)
				if set != nil {
					if !loaded || layout.width == 0 {
						layout.width, layout.height = int64(set.TileWidth), int64(set.TileHeight)
					}
					names = names[:0]
					for _, t := range set.Tiles {
						names = append(names, fmt.Sprintf("%d · %s", t.ID, t.Base.Name))
					}
					if selected.IsZero() && len(set.Sources) > 0 {
						selected = set.Sources[0]
					}
				}
				loaded = true
			}
			if parseErr != nil {
				widgets.LabelWrapped(ui, parseErr.Error(), true)
				return
			}
			if editErr != nil {
				widgets.LabelWrapped(ui, editErr.Error(), true)
			}
			if a.ctx.Docs.InPlay() || src.ReadOnly || !doc.Capabilities.Has(document.EditSource) {
				return
			}
			if !listed || assetRev != a.ctx.AssetRev {
				assetRev, listed = a.ctx.AssetRev, true
				images, paths = images[:0], paths[:0]
				for _, info := range a.ctx.Pipeline.Assets() {
					if info.Kind == asset.ArtTexture {
						images = append(images, info.ID)
						paths = append(paths, info.Path)
					}
				}
			}
			if len(images) > 0 {
				idx := slices.Index(images, selected)
				if idx < 0 {
					idx = 0
				}
				widgets.Combo(ui, ui.ID("sheet"), widgets.Field(ui, i18n.Tr("editor.tiles.sheet", "Atlas image")), &idx, paths, false)
				selected = images[idx]
				if reg, ok := a.ctx.Loader.Texture(selected); ok {
					input := func(key, label string, v *int64, minVal float64) {
						widgets.DragInt64(ui, ui.ID(key), widgets.Field(ui, label), v, widgets.NumberOpts{Min: minVal, Max: 4096, HasMin: true, HasMax: true, Speed: 1})
					}
					input("width", i18n.Tr("editor.tiles.cell_w", "Tile width (px)"), &layout.width, 1)
					input("height", i18n.Tr("editor.tiles.cell_h", "Tile height (px)"), &layout.height, 1)
					input("margin", i18n.Tr("editor.tiles.margin", "Margin (px)"), &layout.margin, 0)
					input("spacing", i18n.Tr("editor.tiles.spacing", "Spacing (px)"), &layout.spacing, 0)
					size := reg.Size()
					if size.X <= 0 || size.Y <= 0 {
						return
					}
					scale := min(body.W/size.X, 128/size.Y)
					r := ui.Cursor().Next(scale * size.Y)
					r.W = size.X * scale
					ui.List().Texture(reg, r, mathx.White)
					if ui.Clicked(ui.ID("pick-atlas-tile"), r) {
						pos := ui.Mouse()
						x, y := int32((pos.X-r.X)/scale), int32((pos.Y-r.Y)/scale)
						for _, tile := range set.Tiles {
							box := tile.Base.Region
							if tile.Base.Sprite == selected && x >= box[0] && y >= box[1] && int64(x) < int64(box[0])+int64(box[2]) && int64(y) < int64(box[1])+int64(box[3]) {
								tileID = tile.ID
								variant = 0
								filter = ""
								break
							}
						}
					}
					cols, rows := layout.grid(int64(size.X), int64(size.Y))
					if cols*rows <= 4096 {
						for x := range cols {
							p := r.X + float32(layout.margin+x*(layout.width+layout.spacing))*scale
							ui.Line(mathx.Vec2{X: p, Y: r.Y}, mathx.Vec2{X: p, Y: r.Y + r.H}, 1, ui.Theme.Accent)
						}
						for y := range rows {
							p := r.Y + float32(layout.margin+y*(layout.height+layout.spacing))*scale
							ui.Line(mathx.Vec2{X: r.X, Y: p}, mathx.Vec2{X: r.X + r.W, Y: p}, 1, ui.Theme.Accent)
						}
					}
					if widgets.Button(ui, i18n.Tr("editor.tiles.slice", "Add tiles from atlas")) {
						var changed bool
						changed, editErr = layout.apply(set, selected, int64(size.X), int64(size.Y))
						if changed {
							src.Code.ReplaceSnapshot(asset.MarshalTileSet(set), false)
							return
						}
					}
					if a.ctx.CanEditSourceArt != nil && a.ctx.CanEditSourceArt(selected) && widgets.Button(ui, i18n.Tr("editor.tiles.edit_sheet", "Open atlas in Art Studio")) {
						editErr = a.ctx.EditSourceArt(selected)
					}
				}
			}
			if len(set.Tiles) == 0 {
				return
			}
			i := slices.IndexFunc(set.Tiles, func(t asset.TileDef) bool { return t.ID == tileID })
			if i < 0 {
				i = 0
			}
			widgets.TextFieldRect(ui, ui.ID("tile-filter"), widgets.Field(ui, i18n.Tr("editor.tiles.filter", "Search names and tags")), &filter, true)
			options := names
			var matches []int
			pick := i
			if query := strings.ToLower(strings.TrimSpace(filter)); query != "" {
				options = nil
				for j, tile := range set.Tiles {
					if strings.Contains(strings.ToLower(names[j]+" "+strings.Join(tile.Base.Tags, " ")), query) {
						options = append(options, names[j])
						matches = append(matches, j)
					}
				}
				if len(matches) == 0 {
					return
				}
				pick = max(0, slices.Index(matches, i))
			}
			widgets.Combo(ui, ui.ID("tile"), widgets.Field(ui, i18n.Tr("editor.tiles.tile", "Tile")), &pick, options, false)
			i = pick
			if matches != nil {
				i = matches[pick]
			}
			if set.Tiles[i].ID != tileID {
				variant = 0
				frameIdx = 0
			}
			t := &set.Tiles[i]
			tileID = t.ID
			ui.PushID(fmt.Sprint(tileID))
			defer ui.PopID()
			alternative := &t.Base
			if len(t.Alternatives) > 0 {
				options := make([]string, 1, len(t.Alternatives)+1)
				options[0] = i18n.Tr("editor.tiles.base", "Base tile")
				for _, alt := range t.Alternatives {
					options = append(options, fmt.Sprintf("%d · %s", alt.ID, alt.Name))
				}
				variant = min(variant, len(options)-1)
				widgets.Combo(ui, ui.ID("alternative"), widgets.Field(ui, i18n.Tr("editor.tiles.variant", "Alternative")), &variant, options, false)
				if variant > 0 {
					alternative = &t.Alternatives[variant-1]
				}
			} else {
				variant = 0
			}
			if len(t.Alternatives) < asset.MaxTileAlternatives && widgets.Button(ui, i18n.Tr("editor.tiles.add_alternative", "Add alternative")) {
				var last asset.AlternativeID
				for _, item := range t.Alternatives {
					last = max(last, item.ID)
				}
				if last == 65535 {
					editErr = errors.New(i18n.Tr("editor.tiles.variant_limit", "The alternative ID range is exhausted."))
				} else {
					copy := *alternative
					copy.ID = last + 1
					t.Alternatives = append(t.Alternatives, copy)
					variant = len(t.Alternatives)
					src.Code.ReplaceSnapshot(asset.MarshalTileSet(set), false)
					return
				}
			}
			sc, h, tm := a.activeTilemap(true)
			if sceneDoc := a.ctx.Doc(); tm != nil && sceneDoc != nil && sceneDoc.Scene() == sc && a.sceneView != nil && !doc.Dirty() {
				widgets.LabelDim(ui, sceneDoc.Name()+" / "+sc.Name(h))
				widgets.Combo(ui, ui.ID("brush"), widgets.Field(ui, i18n.Tr("editor.tiles.brush", "Brush")), &tool, []string{i18n.Tr("editor.tiles.line", "Line"), i18n.Tr("editor.tiles.rect", "Rectangle"), i18n.Tr("editor.tiles.fill", "Flood fill"), i18n.Tr("editor.tiles.freehand", "Freehand")}, false)
				widgets.Checkbox(ui, i18n.Tr("editor.tiles.erase", "Erase cells"), &erase)
				label := i18n.Tr("editor.tiles.paint_scene", "Paint in Scene View")
				if widgets.Button(ui, label) {
					val := tiles.CellValue{Ref: tiles.TileRef{Tileset: doc.Asset, Tile: t.ID, Alternative: alternative.ID}}
					if erase {
						val = tiles.CellValue{}
					}
					a.armTileBrush(sceneDoc, h, authoring.PaintTool(tool), val, label)
					a.ws.Focus(workspace.Scene)
				}
			}
			ui.PushID(fmt.Sprint(variant))
			defer ui.PopID()
			_, rename := widgets.TextFieldRect(ui, ui.ID("name"), widgets.Field(ui, i18n.Tr("editor.tiles.name", "Tile name")), &alternative.Name, false)
			walk := widgets.Checkbox(ui, i18n.Tr("editor.tiles.walkable", "Walkable"), &alternative.Navigation.Walkable)
			oneWay := widgets.Checkbox(ui, i18n.Tr("editor.tiles.one_way", "One-way collision"), &alternative.Physics.OneWay)
			changed := rename || walk || oneWay
			if variant > 0 {
				artIdx := slices.IndexFunc(set.Tiles, func(item asset.TileDef) bool {
					return item.Base.Sprite == alternative.Sprite && item.Base.Region == alternative.Region
				})
				if widgets.Combo(ui, ui.ID("variant-image"), widgets.Field(ui, i18n.Tr("editor.tiles.variant_image", "Image from tile")), &artIdx, names, false) {
					alternative.Sprite, alternative.Region = set.Tiles[artIdx].Base.Sprite, set.Tiles[artIdx].Base.Region
					changed = true
				}
			}
			weightEdit := widgets.DragFloat32(ui, ui.ID("weight"), widgets.Field(ui, i18n.Tr("editor.tiles.weight", "Selection weight")), &alternative.Weight, widgets.NumberOpts{HasMin: true, Min: 0, Speed: 0.05})
			if weightEdit.End {
				changed = true
			}
			tags := strings.Join(alternative.Tags, ", ")
			if _, done := widgets.TextFieldRect(ui, ui.ID("tags"), widgets.Field(ui, i18n.Tr("editor.tiles.tags", "Tags (comma-separated)")), &tags, false); done {
				var next []string
				for tag := range strings.SplitSeq(tags, ",") {
					if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(next, tag) {
						next = append(next, tag)
					}
				}
				if len(next) > 64 {
					editErr = errors.New(i18n.Tr("editor.tiles.tag_limit", "A tile can have up to 64 tags."))
				} else {
					alternative.Tags = next
					changed = true
				}
			}
			if len(alternative.Colliders) == 0 && widgets.Button(ui, i18n.Tr("editor.tiles.add_box", "Add unit-square collider")) {
				alternative.Colliders = []asset.TileShape{{Closed: true, Points: []mathx.Vec2{{}, {X: 1}, {X: 1, Y: 1}, {Y: 1}}}}
				changed = true
			}

			widgets.Checkbox(ui, i18n.Tr("editor.tiles.show_terrain", "Edit terrain labels"), &showTerrain)
			if showTerrain {
				terrain := &alternative.Terrain
				label := func(key, title string, v *int32) {
					value := strconv.FormatInt(int64(*v), 10)
					_, commit := widgets.TextFieldRect(ui, ui.ID(key), widgets.Field(ui, title), &value, false)
					if !commit {
						return
					}
					n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
					if err != nil || n < -1 {
						editErr = errors.New(i18n.Tr("editor.tiles.terrain_invalid", "Use -1 for no terrain or a nonnegative terrain ID."))
						return
					}
					*v = int32(n)
					editErr = nil
					changed = true
				}
				label("center", i18n.Tr("editor.tiles.terrain_center", "Center"), &terrain.Center)
				edges := [4]string{i18n.Tr("editor.tiles.north", "North"), i18n.Tr("editor.tiles.east", "East"), i18n.Tr("editor.tiles.south", "South"), i18n.Tr("editor.tiles.west", "West")}
				corners := [4]string{i18n.Tr("editor.tiles.nw", "Northwest"), i18n.Tr("editor.tiles.ne", "Northeast"), i18n.Tr("editor.tiles.se", "Southeast"), i18n.Tr("editor.tiles.sw", "Southwest")}
				for j := range edges {
					label(fmt.Sprintf("edge%d", j), edges[j], &terrain.Edges[j])
				}
				for j := range corners {
					label(fmt.Sprintf("corner%d", j), corners[j], &terrain.Corners[j])
				}
			}
			if len(t.AnimFrames) > 0 {
				frameIdx = min(frameIdx, len(t.AnimFrames)-1)
				current := int64(frameIdx + 1)
				if widgets.DragInt64(ui, ui.ID("frame"), widgets.Field(ui, i18n.Tr("editor.tiles.frame", "Animation frame")), &current, widgets.NumberOpts{Min: 1, Max: float64(len(t.AnimFrames)), HasMin: true, HasMax: true, Speed: 1}).Changed {
					frameIdx = int(current - 1)
				}
				frame := &t.AnimFrames[frameIdx]
				target := slices.IndexFunc(set.Tiles, func(t asset.TileDef) bool { return t.ID == frame.Tile })
				if widgets.Combo(ui, ui.ID("frame-tile"), widgets.Field(ui, i18n.Tr("editor.tiles.frame_tile", "Frame tile")), &target, names, false) {
					frame.Tile = set.Tiles[target].ID
					changed = true
				}
				duration := fmt.Sprint(frame.DurationMS)
				_, commit := widgets.TextFieldRect(ui, ui.IDInt(frameIdx), widgets.Field(ui, i18n.Tr("editor.tiles.duration", "Frame duration (ms)")), &duration, false)
				if commit {
					n, err := strconv.ParseUint(strings.TrimSpace(duration), 10, 32)
					if err != nil || n == 0 {
						editErr = errors.New(i18n.Tr("editor.tiles.duration_invalid", "Enter a positive whole number of milliseconds."))
					} else {
						frame.DurationMS = uint32(n)
						editErr = nil
						changed = true
					}
				}
				if widgets.Button(ui, i18n.Tr("editor.tiles.remove_frame", "Remove frame")) {
					t.AnimFrames = slices.Delete(t.AnimFrames, frameIdx, frameIdx+1)
					changed = true
				}
			}
			if len(t.AnimFrames) < 1024 && widgets.Button(ui, i18n.Tr("editor.tiles.add_frame", "Add animation frame")) {
				t.AnimFrames = append(t.AnimFrames, asset.TileAnimFrame{Tile: t.ID, DurationMS: 100})
				frameIdx = len(t.AnimFrames) - 1
				changed = true
			}
			if changed {
				src.Code.ReplaceSnapshot(asset.MarshalTileSet(set), false)
			}
		}
	})(d)
}

func (a *App) registerTileSetCreate() error {
	ed := a.ctx
	ask := func(dir string) error {
		ed.Ask(context.Question{
			Title:   i18n.Tr("editor.tiles.new", "New tile set"),
			Fields:  []string{i18n.Tr("editor.art.source_path", "Source path")},
			Values:  []string{assetops.UniqueFile(ed, dir, "tiles", ".aetileset")},
			Buttons: []string{i18n.Tr("editor.art.create", "Create"), i18n.Tr("editor.art.cancel", "Cancel")},
			Submit: func(values []string) {
				if len(values) != 1 {
					return
				}
				rel := strings.TrimSpace(values[0])
				if path.Ext(rel) != ".aetileset" {
					ed.Notify(context.LevelError, i18n.Tr("editor.tiles.extension", "Choose a path ending in .aetileset."))
					return
				}
				if ed.CreateAsset == nil || ed.Docs.InPlay() {
					return
				}
				id, err := ed.CreateAsset(rel, asset.MarshalTileSet(asset.NewTileSetDoc(16, 16)))
				if err == nil {
					_, err = ed.OpenAsset(id)
				}
				if err != nil {
					ed.Notify(context.LevelError, err.Error())
				}
			},
		})
		return nil
	}
	return a.ext.CreateAction(context.CreateAction{Key: "tiles.tileset", Name: i18n.Tr("editor.tiles.new", "New tile set"), Category: "Files", Icon: "file.tileset", RunInFolder: ask, Run: func(ids.NodeID) error { return ask(ed.AssetCreateDirectory("assets")) }})
}

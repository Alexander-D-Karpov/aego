package authoring

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/modules/tiles"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/scene/mutate"
	"go.akarpov.ru/aego/scene/sceneio"
)

type objectEntry struct {
	Node, Digest string
	Properties   json.RawMessage
	References   map[string]string `json:",omitempty"`
}

type objectBaseline struct {
	Sets                          map[string]string `json:",omitempty"`
	Version                       int
	Format, Project, Level, Layer string
	Objects                       map[string]objectEntry
}

type ObjectPlan struct {
	SourceNodes                        map[string]string
	Added, Updated, Removed, Conflicts []string
	Diagnostics                        []tiles.ImportDiagnostic
	Ops                                []mutate.Op `json:"-"`
}

func objectNodeID(parent ids.NodeID, source *tiles.ObjectLayerSource, key string) ids.NodeID {
	sum := sha256.Sum256([]byte(source.Format + "\x00" + source.Level + "\x00" + source.Layer + "\x00" + key))
	return ids.DeriveNodeID(parent, ids.NodeID{Hi: binary.BigEndian.Uint64(sum[:8]), Lo: binary.BigEndian.Uint64(sum[8:16])})
}

func digest(data []byte) string { hash := sha256.Sum256(data); return hex.EncodeToString(hash[:]) }

// PrepareObjects compares the source, the last imported subtree and the current editable nodes before constructing one transaction for the layer.
func PrepareObjects(sc *scene.Scene, parent scene.NodeHandle, src *tiles.ObjectLayerSource) (ObjectPlan, error) {
	const maxObjects = 16384
	var plan ObjectPlan
	tm, ok := scene.Get[tiles.Tilemap2D](sc, parent)
	if !ok || src == nil || len(src.Objects) > maxObjects {
		return plan, fmt.Errorf("invalid object import destination or object count")
	}
	data, field := tm.TiledImportData, "tiledImportData"
	if src.Format == "LDtk" {
		data, field = tm.LDtkImportData, "ldtkImportData"
	}
	next := objectBaseline{Version: 1, Format: src.Format, Project: src.Project, Level: src.Level, Layer: src.Layer, Objects: map[string]objectEntry{}, Sets: src.Sets}
	old := objectBaseline{}
	if data != "" {
		if err := json.Unmarshal([]byte(data), &old); err != nil || old.Version != 1 || old.Format != next.Format || old.Project != next.Project || old.Level != next.Level || old.Layer != next.Layer || old.Objects == nil || len(old.Objects) > maxObjects {
			return plan, fmt.Errorf("destination belongs to a different import or has an invalid object baseline")
		}
	}
	plan.Diagnostics = slices.Clone(src.Diagnostics)
	plan.SourceNodes = map[string]string{}
	for _, obj := range src.Objects {
		plan.SourceNodes[obj.ID] = objectNodeID(sc.ID(parent), src, obj.ID).String()
	}
	id := sc.ID(parent)
	var external map[string]string
	localLib := sceneio.NewLibrary(sc.Registry(), sc.Resolver())
	temp := scene.New(sc.Types(), sc.Resolver(), scene.Options{})
	lib := sceneio.NewLibrary(temp.Registry(), temp.Resolver())
	scale := tm.GridSpec().CellSize
	scale = mathx.V2(scale.X/src.CellSize.X, scale.Y/src.CellSize.Y)
	if !(scale.X > 0 && scale.X <= math.MaxFloat32 && scale.Y > 0 && scale.Y <= math.MaxFloat32) {
		return plan, fmt.Errorf("invalid source or destination cell size")
	}
	desired := map[string][]byte{}
	total := 0
	for _, obj := range src.Objects {
		key := obj.ID
		if key == "" || desired[key] != nil {
			return plan, fmt.Errorf("object has missing or duplicate source ID %q", key)
		}
		nodeID := objectNodeID(id, src, key)
		n := temp.CreateWithID(temp.Root(), obj.Name, nodeID)
		if err := objectGeometry(temp, n, obj, scale); err != nil {
			return plan, fmt.Errorf("object %s: %w", key, err)
		}
		temp.Flush()
		fragment := sceneio.SaveSubtreeWith(temp, n, lib)
		total += len(fragment) + len(obj.Properties)
		if total > 32<<20 {
			return plan, fmt.Errorf("object layer exceeds 32 MiB import budget")
		}
		entry := objectEntry{Node: nodeID.String(), Digest: digest(fragment), Properties: obj.Properties}
		for _, field := range slices.Sorted(maps.Keys(obj.References)) {
			target := obj.References[field]
			if entry.References == nil {
				entry.References = map[string]string{}
			}
			mapped := plan.SourceNodes[target]
			if mapped == "" {
				if external == nil {
					external = importedReferences(sc, parent, src)
				}
				mapped = external[target]
			}
			if mapped != "" {
				entry.References[field] = mapped
			} else {
				plan.Diagnostics = append(plan.Diagnostics, tiles.ImportDiagnostic{Code: tiles.CodeImportLoss, Warning: true, Message: fmt.Sprintf("object %s property %s references source object %s without a unique destination node", key, field, target)})
			}
		}
		next.Objects[key], desired[key] = entry, fragment
	}
	keys := maps.Clone(desired)
	for key := range old.Objects {
		if _, ok := keys[key]; !ok {
			keys[key] = nil
		}
	}
	parentRef := "#" + id.String()
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		prior, owned := old.Objects[key]
		now, present := next.Objects[key]
		nodeID := objectNodeID(id, src, key)
		if owned && (prior.Node != nodeID.String() || len(prior.Digest) != 64) {
			return plan, fmt.Errorf("invalid ownership record for %q", key)
		}
		// Preserve hand edits and deletions when the imported geometry itself is unchanged.
		if present && owned && now.Digest == prior.Digest {
			continue
		}
		h := sc.Handle(nodeID)
		ref := "#" + nodeID.String()
		switch {
		case !owned && h.IsZero():
			plan.Added = append(plan.Added, key)
			plan.Ops = append(plan.Ops, mutate.Insert(parentRef, string(desired[key])))
		case !present && h.IsZero():
		case !owned || h.IsZero() || sc.Parent(h) != parent:
			plan.Conflicts = append(plan.Conflicts, key)
		default:
			local := digest(sceneio.SaveSubtreeWith(sc, h, localLib))
			switch {
			case present && local == now.Digest:
			case local != prior.Digest:
				plan.Conflicts = append(plan.Conflicts, key)
			case !present:
				plan.Removed = append(plan.Removed, key)
				plan.Ops = append(plan.Ops, mutate.RemoveNode(ref))
			default:
				plan.Updated = append(plan.Updated, key)
				plan.Ops = append(plan.Ops, mutate.Replace(ref, string(desired[key])))
			}
		}
	}
	if len(plan.Conflicts) > 0 {
		plan.Ops = nil
		return plan, nil
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return plan, err
	}
	if string(raw) != data {
		plan.Ops = append(plan.Ops, mutate.SetValue(parentRef, tiles.NameTilemap+"."+field, aetext.String(string(raw))))
	}
	return plan, nil
}

func objectGeometry(sc *scene.Scene, n scene.NodeHandle, obj tiles.MapObject, scale mathx.Vec2) error {
	pos := obj.Position.Mul(scale)
	if math.IsInf(float64(pos.X), 0) || math.IsInf(float64(pos.Y), 0) || math.IsNaN(float64(pos.X)) || math.IsNaN(float64(pos.Y)) {
		return fmt.Errorf("invalid position")
	}
	sc.SetPosition(n, canonicalPoint(pos))
	sc.SetEnabled(n, obj.Visible)
	// Apply anisotropic conversion to the rotated source coordinates.
	sc.SetRotation(n, obj.Rotation+0.0)
	local := func(p mathx.Vec2) mathx.Vec2 {
		return canonicalPoint(p.Rotated(obj.Rotation).Mul(scale).Rotated(-obj.Rotation))
	}
	if !obj.Tile.IsEmpty() {
		if scale.X != scale.Y && obj.Rotation != 0 {
			return fmt.Errorf("TIL005: rotated tile object on a nonuniform destination grid needs shear")
		}
		tm := scene.Add[tiles.Tilemap2D](sc, n)
		*tm = tiles.DefaultTilemap2D()
		tm.Tileset.ID = obj.Tile.Ref.Tileset
		tm.Tint = obj.Color
		tm.CellSize = obj.Size.Mul(scale)
		tm.Origin = canonicalPoint(tm.CellSize.Mul(obj.Pivot).Neg())
		layer := tiles.NewTilemapLayer(obj.Name, tm.GridSpec())
		layer.SetCell(tiles.CellCoord{}, obj.Tile)
		tm.ChunkData = tiles.EncodeLayerChunks(layer)
		return nil
	}
	if len(obj.Line) > 0 {
		line := scene.Add[tiles.SplineMesh2D](sc, n)
		line.Width, line.MiterLimit = min(scale.X, scale.Y), 2
		line.GenerateCollision = false
		line.Curve = tiles.Curve2D{Subdivisions: 1}
		for _, pt := range obj.Line {
			line.Curve.Points = append(line.Curve.Points, tiles.BezierPoint{Position: local(pt)})
		}
		_, _, _, err := line.BuildSplineStrip()
		return err
	}
	pts := obj.Polygon
	if len(pts) == 0 {
		if obj.Point || obj.Size.X == 0 || obj.Size.Y == 0 {
			return nil
		}
		a := obj.Pivot.Mul(obj.Size).Neg()
		pts = []mathx.Vec2{a, a.Add(mathx.V2(obj.Size.X, 0)), a.Add(obj.Size), a.Add(mathx.V2(0, obj.Size.Y))}
	}
	mesh := scene.Add[tiles.PolygonMesh2D](sc, n)
	mesh.Vertices = nil
	mesh.GenerateCollision = false
	for i, pt := range pts {
		mesh.Vertices = append(mesh.Vertices, tiles.PolygonVertex{ID: int32(i + 1), Position: local(pt), Color: obj.Color})
	}
	mesh.NextVertexID = int32(len(pts) + 1)
	return mesh.Validate()
}

// The text reader accepts -0 as integer zero. Normalize signed zero before hashing a generated subtree so reopening preserves its import baseline.
func canonicalPoint(p mathx.Vec2) mathx.Vec2 { return mathx.V2(p.X+0.0, p.Y+0.0) }

// A source ID may occur in multiple copies of the same level. Prefer the selected layer and resolve external references only to a unique live node.
func importedReferences(sc *scene.Scene, parent scene.NodeHandle, src *tiles.ObjectLayerSource) map[string]string {
	result := map[string]string{}
	scene.Query1[tiles.Tilemap2D](sc).Each(func(h scene.NodeHandle, tm *tiles.Tilemap2D) {
		if h == parent {
			return
		}
		data := tm.TiledImportData
		if src.Format == "LDtk" {
			data = tm.LDtkImportData
		}
		if len(data) == 0 || len(data) > 32<<20 {
			return
		}
		var b objectBaseline
		if json.Unmarshal([]byte(data), &b) != nil || b.Version != 1 || b.Format != src.Format || b.Project != src.Project {
			return
		}
		layer := tiles.ObjectLayerSource{Format: b.Format, Level: b.Level, Layer: b.Layer}
		for key, entry := range b.Objects {
			id := objectNodeID(sc.ID(h), &layer, key)
			node := sc.Handle(id)
			if entry.Node != id.String() || node.IsZero() || sc.Parent(node) != h {
				continue
			}
			if _, seen := result[key]; seen {
				result[key] = ""
			} else {
				result[key] = entry.Node
			}
		}
	})
	return result
}

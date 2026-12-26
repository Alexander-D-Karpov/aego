package tiles

import (
	"cmp"
	"math"
	"slices"

	"go.akarpov.ru/aego/core/ids"

	"go.akarpov.ru/aego/asset"
)

type TerrainMode uint8

const (
	TerrainCorner   TerrainMode = iota // 4 corners (16 combinations for binary)
	TerrainEdge                        // 4 cardinal edges (16 combinations for binary)
	TerrainMixed                       // 4 edges + 4 corners (Blob47 / full peering)
	TerrainBlob47                      // 8-neighbor masked blob (47 canonical tiles)
	TerrainBinary16                    // 4-neighbor cardinal bitmask (0..15)
)

// NeighborMask8 uses clockwise bits 0–7 from N (0,-1), with +X right and +Y down.
type NeighborMask8 uint8

const (
	BitN NeighborMask8 = 1 << iota
	BitNE
	BitE
	BitSE
	BitS
	BitSW
	BitW
	BitNW
)

var neighborOffsets8 = [8]CellCoord{
	{X: 0, Y: -1},  // N
	{X: 1, Y: -1},  // NE
	{X: 1, Y: 0},   // E
	{X: 1, Y: 1},   // SE
	{X: 0, Y: 1},   // S
	{X: -1, Y: 1},  // SW
	{X: -1, Y: 0},  // W
	{X: -1, Y: -1}, // NW
}

// CanonicalizeBlob47 removes diagonal bits without both adjacent edges, reducing 256 masks to 47 tiles.
func CanonicalizeBlob47(mask NeighborMask8) NeighborMask8 {
	out := mask & (BitN | BitE | BitS | BitW)
	if mask&BitN != 0 && mask&BitE != 0 && mask&BitNE != 0 {
		out |= BitNE
	}
	if mask&BitE != 0 && mask&BitS != 0 && mask&BitSE != 0 {
		out |= BitSE
	}
	if mask&BitS != 0 && mask&BitW != 0 && mask&BitSW != 0 {
		out |= BitSW
	}
	if mask&BitW != 0 && mask&BitN != 0 && mask&BitNW != 0 {
		out |= BitNW
	}
	return out
}

type WeightedCandidate struct {
	Ref       TileRef
	Transform TileTransform
	Weight    float32
}

type TerrainRule struct {
	ID              uint32
	Name            string
	Priority        int32
	IntGridValue    int32
	Mode            TerrainMode
	RequiredMask    NeighborMask8
	ForbiddenMask   NeighborMask8
	AllowTransforms uint8 // Bitmask of allowed TileTransform (0..7)
	Outputs         []WeightedCandidate
	Fallback        CellValue
	HasFallback     bool
}

type TerrainRuleSet struct {
	Version uint32
	Seed    uint64
	Rules   []TerrainRule
}

type TerrainMissingDiag struct {
	Code         string
	Cell         CellCoord
	IntGridValue int32
	Mask         NeighborMask8
}

// DeterministicChoice selects a weighted candidate from seed, rule version, rule ID and cell, independent of traversal order.
func DeterministicChoice(seed uint64, ruleVersion, ruleID uint32, c CellCoord, candidates []WeightedCandidate) CellValue {
	if len(candidates) == 0 {
		return CellValue{}
	}
	if len(candidates) == 1 {
		return CellValue{Ref: candidates[0].Ref, Transform: candidates[0].Transform}
	}
	var total float64
	for _, cand := range candidates {
		w := float64(cand.Weight)
		if w <= 0 {
			w = 1
		}
		total += w
	}
	h := seed ^ (uint64(uint32(c.X))*0x9e3779b97f4a7c15 + uint64(uint32(c.Y))*0xbf58476d1ce4e5b9)
	h ^= uint64(ruleVersion)<<32 | uint64(ruleID)
	h = (h ^ (h >> 30)) * 0xbf58476d1ce4e5b9
	h = (h ^ (h >> 27)) * 0x94d049bb133111eb
	h = h ^ (h >> 31)

	pick := (float64(h>>11) / float64(1<<53)) * total
	var acc float64
	for _, cand := range candidates {
		w := float64(cand.Weight)
		if w <= 0 {
			w = 1
		}
		acc += w
		if pick <= acc {
			return CellValue{Ref: cand.Ref, Transform: cand.Transform}
		}
	}
	last := candidates[len(candidates)-1]
	return CellValue{Ref: last.Ref, Transform: last.Transform}
}

func SampleNeighborMask8(intGrid map[CellCoord]int32, center CellCoord, val int32) NeighborMask8 {
	var mask NeighborMask8
	for i, off := range neighborOffsets8 {
		x, y := int64(center.X)+int64(off.X), int64(center.Y)+int64(off.Y)
		if x < math.MinInt32 || x > math.MaxInt32 || y < math.MinInt32 || y > math.MaxInt32 {
			continue
		}
		nc := CellCoord{X: int32(x), Y: int32(y)}
		if intGrid[nc] == val {
			mask |= 1 << i
		}
	}
	return mask
}

// EvaluateTerrainRegion computes visual edits for the region and one-cell halo without touching locked overrides.
func EvaluateTerrainRegion(
	intGrid map[CellCoord]int32,
	lockedOverrides map[CellCoord]bool,
	rules *TerrainRuleSet,
	targetLayer *TilemapLayer,
	dirtyRegion CellRect,
) ([]CellEdit, []TerrainMissingDiag) {
	if rules == nil || targetLayer == nil {
		return nil, nil
	}
	if dirtyRegion.MinX > dirtyRegion.MaxX || dirtyRegion.MinY > dirtyRegion.MaxY {
		return nil, nil
	}
	x0, x1 := max(math.MinInt32, int64(dirtyRegion.MinX)-1), min(math.MaxInt32, int64(dirtyRegion.MaxX)+1)
	y0, y1 := max(math.MinInt32, int64(dirtyRegion.MinY)-1), min(math.MaxInt32, int64(dirtyRegion.MaxY)+1)
	sortedRules := slices.Clone(rules.Rules)
	slices.SortStableFunc(sortedRules, func(a, b TerrainRule) int {
		if a.Priority != b.Priority {
			return cmp.Compare(b.Priority, a.Priority)
		}
		return cmp.Compare(a.ID, b.ID)
	})

	var edits []CellEdit
	var missing []TerrainMissingDiag

	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			c := CellCoord{X: int32(x), Y: int32(y)}
			if lockedOverrides != nil && lockedOverrides[c] {
				continue // Preserve manual overrides.
			}
			val := intGrid[c]
			before := targetLayer.GetCell(c)
			if val == 0 {
				if !before.IsEmpty() {
					edits = append(edits, CellEdit{Cell: c, Before: before, After: CellValue{}})
				}
				continue
			}
			rawMask := SampleNeighborMask8(intGrid, c, val)
			chosen, matched := matchTerrainCell(rules, sortedRules, c, val, rawMask)
			if !matched {
				missing = append(missing, TerrainMissingDiag{Code: CodeMissingTerrain, Cell: c, IntGridValue: val, Mask: rawMask})
				continue
			}
			if before != chosen {
				edits = append(edits, CellEdit{Cell: c, Before: before, After: chosen})
			}
		}
	}
	return edits, missing
}

func matchTerrainCell(rules *TerrainRuleSet, sortedRules []TerrainRule, c CellCoord, val int32, rawMask NeighborMask8) (CellValue, bool) {
	matched := false
	var chosen CellValue
	for i := range sortedRules {
		r := &sortedRules[i]
		if r.IntGridValue != val {
			continue
		}
		mask := rawMask
		switch r.Mode {
		case TerrainBlob47:
			mask = CanonicalizeBlob47(rawMask)
		case TerrainBinary16, TerrainEdge:
			mask = rawMask & (BitN | BitE | BitS | BitW)
		}
		if mask&r.RequiredMask == r.RequiredMask && mask&r.ForbiddenMask == 0 {
			chosen = DeterministicChoice(rules.Seed, rules.Version, r.ID, c, r.Outputs)
			matched = !chosen.IsEmpty()
			break
		}
	}
	if !matched {
		// Check explicit fallback on the highest-priority rule for this IntGrid value
		for i := range sortedRules {
			if sortedRules[i].IntGridValue == val && sortedRules[i].HasFallback {
				chosen = sortedRules[i].Fallback
				matched = true
				break
			}
		}
	}
	return chosen, matched
}

// MatchPeeringTile finds matching terrain sides/corners, including rotated or flipped variants when allowed.
func MatchPeeringTile(tsID ids.AssetID, doc *asset.TileSetDoc, want asset.TerrainPeering, allowTransforms bool) []WeightedCandidate {
	if doc == nil {
		return nil
	}
	var out []WeightedCandidate
	checkAlt := func(tid asset.TileID, alt *asset.TileAlternative) {
		maxTr := TileTransform(0)
		if allowTransforms {
			maxTr = TransformMask
		}
		for tr := TileTransform(0); tr <= maxTr; tr++ {
			tp := transformPeering(alt.Terrain, tr)
			if peeringMatches(tp, want) {
				out = append(out, WeightedCandidate{
					Ref:       TileRef{Tileset: tsID, Tile: tid, Alternative: alt.ID},
					Transform: tr,
					Weight:    alt.Weight,
				})
				if !allowTransforms {
					break
				}
			}
		}
	}
	for i := range doc.Tiles {
		t := &doc.Tiles[i]
		checkAlt(t.ID, &t.Base)
		for j := range t.Alternatives {
			checkAlt(t.ID, &t.Alternatives[j])
		}
	}
	return out
}

func transformPeering(p asset.TerrainPeering, tr TileTransform) asset.TerrainPeering {
	if tr == TransformNone {
		return p
	}
	out := p
	// Edges: 0=N, 1=E, 2=S, 3=W. Corners: 0=NW, 1=NE, 2=SE, 3=SW
	if tr&TransformFlipD != 0 {
		// Swap (x,y): N<->W (0<->3), E<->S (1<->2); NE<->SW (1<->3)
		out.Edges[0], out.Edges[3] = out.Edges[3], out.Edges[0]
		out.Edges[1], out.Edges[2] = out.Edges[2], out.Edges[1]
		out.Corners[1], out.Corners[3] = out.Corners[3], out.Corners[1]
	}
	if tr&TransformFlipH != 0 {
		// Flip X: E<->W (1<->3); NW<->NE (0<->1), SW<->SE (3<->2)
		out.Edges[1], out.Edges[3] = out.Edges[3], out.Edges[1]
		out.Corners[0], out.Corners[1] = out.Corners[1], out.Corners[0]
		out.Corners[3], out.Corners[2] = out.Corners[2], out.Corners[3]
	}
	if tr&TransformFlipV != 0 {
		// Flip Y: N<->S (0<->2); NW<->SW (0<->3), NE<->SE (1<->2)
		out.Edges[0], out.Edges[2] = out.Edges[2], out.Edges[0]
		out.Corners[0], out.Corners[3] = out.Corners[3], out.Corners[0]
		out.Corners[1], out.Corners[2] = out.Corners[2], out.Corners[1]
	}
	return out
}

func peeringMatches(got, want asset.TerrainPeering) bool {
	if want.Center >= 0 && got.Center != want.Center {
		return false
	}
	for i := range 4 {
		if want.Edges[i] >= 0 && got.Edges[i] != want.Edges[i] {
			return false
		}
		if want.Corners[i] >= 0 && got.Corners[i] != want.Corners[i] {
			return false
		}
	}
	return true
}

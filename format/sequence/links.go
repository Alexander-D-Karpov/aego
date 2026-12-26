package sequence

import (
	"fmt"

	"go.akarpov.ru/aego/core/ids"
)

const MaxDepth = 8

// CheckAssets validates reachable clips before any roles or playback resources are acquired.
func (p *Program) CheckAssets(id ids.AssetID, src Source, check func(string, ids.AssetID) error) error {
	return p.visitAssets(id, src, check, nil)
}

func (p *Program) visitAssets(id ids.AssetID, src Source, check func(string, ids.AssetID) error, programs map[ids.AssetID]*Program) error {
	active := map[ids.AssetID]bool{}
	heights := map[ids.AssetID]int{}
	budget, clips := MaxSource*2, MaxClips
	var visit func(*Program, ids.AssetID, int) (int, error)
	visit = func(p *Program, id ids.AssetID, depth int) (int, error) {
		if depth > MaxDepth {
			return 0, fmt.Errorf("sequence nesting exceeds %d", MaxDepth)
		}
		if active[id] {
			return 0, fmt.Errorf("sequence cycle at %s", id.String())
		}
		active[id] = true
		defer delete(active, id)
		height := 1
		for _, t := range p.score.Tracks {
			clips -= len(t.Clips)
			if clips < 0 {
				return 0, fmt.Errorf("nested clip limit exceeded")
			}
			for _, c := range t.Clips {
				if c.Asset.IsZero() {
					continue
				}
				if check != nil {
					if err := check(t.Kind, c.Asset); err != nil {
						return 0, fmt.Errorf("clip %q: %w", c.ID, err)
					}
				}
				if t.Kind != "nested" {
					continue
				}
				if active[c.Asset] {
					return 0, fmt.Errorf("sequence cycle at %s", c.Asset.String())
				}
				n := heights[c.Asset]
				if n == 0 {
					if src == nil {
						return 0, fmt.Errorf("missing nested sequence resolver")
					}
					b, ok := src.Sequence(c.Asset)
					budget -= len(b)
					if !ok || budget < 0 {
						return 0, fmt.Errorf("missing or oversized nested sequence %s", c.Asset.String())
					}
					child, err := Decode(b, c.ID)
					if err != nil {
						return 0, err
					}
					if programs != nil {
						programs[c.Asset] = child
					}
					n, err = visit(child, c.Asset, depth+1)
					if err != nil {
						return 0, err
					}
				}
				if depth+n > MaxDepth {
					return 0, fmt.Errorf("clip %q exceeds nesting limit", c.ID)
				}
				height = max(height, n+1)
			}
		}
		heights[id] = height
		return height, nil
	}
	_, err := visit(p, id, 1)
	return err
}

// DialogueCalls visits blocking dialogue requests in playback order, including the visible parts of nested clips.
func (p *Program) DialogueCalls(visit func(marker string, graph ids.AssetID, entry string) error) error {
	for _, m := range p.events() {
		if !m.Dialogue.IsZero() {
			if err := visit(m.ID, m.Dialogue, m.Target); err != nil {
				return err
			}
		}
	}
	return nil
}

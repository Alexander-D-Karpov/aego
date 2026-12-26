package editor

import (
	"cmp"
	"slices"

	"go.akarpov.ru/aego/core/mathx"
)

// IDs preserve the document's stacking order even when the spatial index changes.
type canvasItem struct {
	box mathx.AABB2
	id  int
}

type canvasTree struct {
	bounds      mathx.AABB2
	items       []canvasItem
	left, right *canvasTree
}

func buildCanvasTree(items []canvasItem) *canvasTree {
	if len(items) == 0 {
		return nil
	}
	t := &canvasTree{bounds: items[0].box}
	for _, it := range items[1:] {
		t.bounds = t.bounds.Union(it.box)
	}
	if len(items) <= 12 {
		t.items = items
		return t
	}
	size := t.bounds.Size()
	slices.SortFunc(items, func(a, b canvasItem) int {
		p, q := a.box.Center(), b.box.Center()
		if size.X > size.Y {
			return cmp.Compare(p.X, q.X)
		}
		return cmp.Compare(p.Y, q.Y)
	})
	mid := len(items) / 2
	t.left, t.right = buildCanvasTree(items[:mid]), buildCanvasTree(items[mid:])
	return t
}

func (t *canvasTree) query(box mathx.AABB2, out []int) []int {
	if t == nil || !t.bounds.Intersects(box) {
		return out
	}
	if t.left != nil {
		return t.right.query(box, t.left.query(box, out))
	}
	for _, item := range t.items {
		if item.box.Intersects(box) {
			out = append(out, item.id)
		}
	}
	return out
}

type canvasEdge struct{ from, port, to int }
type canvasGroup struct {
	name    string
	box     mathx.AABB2
	members []int
}

type canvasIndex struct {
	tree     *canvasTree
	edges    []canvasEdge
	groups   []canvasGroup
	affected map[int][]int
	hits     []int
}

func (v *graphView) indexLayout() {
	ix := canvasIndex{affected: make(map[int][]int)}
	items := make([]canvasItem, 0, len(v.cards))
	names := map[string][]int{}
	for i := range v.cards {
		c := &v.cards[i]
		box := mathx.AABB2{Min: c.pos, Max: c.pos.Add(mathx.V2(cardWidth, c.height()))}
		items = append(items, canvasItem{box, i})
		if c.frame != "" {
			names[c.frame] = append(names[c.frame], i)
		}
	}
	for i := range v.cards {
		c := &v.cards[i]
		for j, to := range c.outs {
			dest := v.index[to]
			a := socket(mathx.Rect{X: c.pos.X, Y: c.pos.Y, W: cardWidth, H: c.height()}, j, len(c.outs))
			b := items[dest].box.Min
			b.Y += v.cards[dest].height() / 2
			id := len(items)
			items = append(items, canvasItem{mathx.AABB2{Min: a, Max: a}.Union(mathx.AABB2{Min: b, Max: b}), id})
			ix.edges = append(ix.edges, canvasEdge{i, j, dest})
			ix.affected[i] = append(ix.affected[i], id)
			ix.affected[dest] = append(ix.affected[dest], id)
		}
	}
	for name, members := range names {
		box := items[members[0]].box
		for _, i := range members[1:] {
			box = box.Union(items[i].box)
		}
		ix.groups = append(ix.groups, canvasGroup{name, box, members})
	}
	slices.SortFunc(ix.groups, func(a, b canvasGroup) int { return cmp.Compare(a.name, b.name) })
	for _, group := range ix.groups {
		id := len(items)
		for _, i := range group.members {
			ix.affected[i] = append(ix.affected[i], id)
		}
		items = append(items, canvasItem{group.box, id})
	}
	ix.tree = buildCanvasTree(items)
	v.spatial = ix
}

func (v *graphView) visibleLayout(area mathx.Rect) (cards, edges, groups []int) {
	ix := &v.spatial
	// Include the title and sockets outside the logical rectangle, plus float32 rounding at distant coordinates.
	half := mathx.V2((area.W*.5+30)/v.zoom+4, (area.H*.5+30)/v.zoom+4)
	ix.hits = ix.tree.query(mathx.AABB2{Min: v.center.Sub(half), Max: v.center.Add(half)}, ix.hits[:0])
	if v.dragging {
		add := func(id string) {
			if i, ok := v.index[id]; ok {
				ix.hits = append(ix.hits, i)
				ix.hits = append(ix.hits, ix.affected[i]...)
			}
		}
		add(v.selected)
		for key := range v.group {
			add(key)
		}
	}
	slices.Sort(ix.hits)
	if v.dragging {
		ix.hits = slices.Compact(ix.hits)
	}
	a, _ := slices.BinarySearch(ix.hits, len(v.cards))
	b, _ := slices.BinarySearch(ix.hits, len(v.cards)+len(ix.edges))
	return ix.hits[:a], ix.hits[a:b], ix.hits[b:]
}

package grid

// Search entries use an epoch so a new query does not clear the whole table.
type navSearchEntry struct {
	cell   CellCoord
	parent CellCoord
	score  float32
	cost   float32
	epoch  uint32
	closed bool
}

func (g *gridSearchBuffers) beginSearch() {
	g.searchEpoch++
	if g.searchEpoch == 0 {
		clear(g.searchEntries)
		g.searchEpoch = 1
	}
	g.searchUsed = 0
	g.searchOpen = g.searchOpen[:0]
	if len(g.searchEntries) == 0 {
		g.searchEntries = make([]navSearchEntry, 32)
	}
}

func navSearchHash(c CellCoord) uint64 {
	x := uint64(uint32(c.X))<<32 | uint64(uint32(c.Y))
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func (g *gridSearchBuffers) searchIndex(c CellCoord) (int, bool) {
	mask := len(g.searchEntries) - 1
	for i := int(navSearchHash(c) & uint64(mask)); ; i = (i + 1) & mask {
		entry := &g.searchEntries[i]
		if entry.epoch != g.searchEpoch {
			return i, false
		}
		if entry.cell == c {
			return i, true
		}
	}
}

func (g *gridSearchBuffers) searchGet(c CellCoord) (*navSearchEntry, bool) {
	i, ok := g.searchIndex(c)
	if !ok {
		return nil, false
	}
	return &g.searchEntries[i], true
}

func (g *gridSearchBuffers) searchInsert(c CellCoord) *navSearchEntry {
	i, ok := g.searchIndex(c)
	if ok {
		return &g.searchEntries[i]
	}
	if (g.searchUsed+1)*4 >= len(g.searchEntries)*3 {
		old := g.searchEntries
		g.searchEntries = make([]navSearchEntry, len(old)*2)
		for j := range old {
			if old[j].epoch == g.searchEpoch {
				i, _ := g.searchIndex(old[j].cell)
				g.searchEntries[i] = old[j]
			}
		}
		i, _ = g.searchIndex(c)
	}
	g.searchEntries[i] = navSearchEntry{cell: c, epoch: g.searchEpoch}
	g.searchUsed++
	return &g.searchEntries[i]
}

func (h *astarHeap) pushNode(node astarNode) {
	*h = append(*h, node)
	for j := len(*h) - 1; j > 0; {
		i := (j - 1) / 2
		if !h.Less(j, i) {
			break
		}
		h.Swap(i, j)
		j = i
	}
}

func (h *astarHeap) popNode() astarNode {
	n := len(*h) - 1
	h.Swap(0, n)
	for i := 0; ; {
		left := 2*i + 1
		if left >= n || left < 0 {
			break
		}
		j := left
		if right := left + 1; right < n && h.Less(right, left) {
			j = right
		}
		if !h.Less(j, i) {
			break
		}
		h.Swap(i, j)
		i = j
	}
	node := (*h)[n]
	*h = (*h)[:n]
	return node
}

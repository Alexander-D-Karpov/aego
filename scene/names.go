package scene

import (
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/strs"
)

func (s *Scene) ID(h NodeHandle) ids.NodeID {
	n, ok := s.nodes.Get(h)
	if !ok {
		return ids.NodeID{}
	}
	return n.id
}

func (s *Scene) Handle(id ids.NodeID) NodeHandle {
	return s.byID[id]
}

func (s *Scene) Name(h NodeHandle) string {
	n, ok := s.nodes.Get(h)
	if !ok {
		return ""
	}
	return s.interner.String(n.name)
}

func (s *Scene) NameID(h NodeHandle) strs.StringID {
	n, ok := s.nodes.Get(h)
	if !ok {
		return strs.Empty
	}
	return n.name
}

func (s *Scene) SetName(h NodeHandle, name string) string {
	n, ok := s.node(h)
	if !ok {
		return ""
	}
	if name == "" {
		name = "Node"
	}
	unique := s.uniqueName(n.parent, name, h)
	s.rename(h, n, unique)
	s.emit(Event{Kind: EvNodeRenamed, Node: h, ID: n.id})
	return unique
}

func (s *Scene) rename(h NodeHandle, n *nodeData, unique string) {
	s.removeNameIndex(h, n)
	n.name = s.interner.Intern(unique)
	s.insertNameIndex(h, n)
	s.touch()
}

func (s *Scene) uniqueName(parent NodeHandle, name string, self NodeHandle) string {
	id, ok := s.interner.Lookup(name)
	if ok {
		if existing, taken := s.byName[nameKey{parent: parent, name: id}]; !taken || existing == self {
			return name
		}
	} else {
		return name
	}
	base := name
	if i := strings.LastIndexByte(name, '_'); i > 0 {
		if _, err := strconv.Atoi(name[i+1:]); err == nil {
			base = name[:i]
		}
	}
	key := suffixKey{parent: parent, base: base}
	first := max(firstSuffix, s.freeSuffix[key])
	if n, ok := s.node(self); ok && s.byName[nameKey{parent: parent, name: n.name}] == self {
		// A node that already holds one of the skipped numbers keeps it.
		current := s.interner.String(n.name)
		if b, k, ok := splitSuffix(current); ok && b == base && k < first {
			return current
		}
	}
	for n := first; n < 1<<20; n++ {
		candidate := base + "_" + strconv.Itoa(n)
		if cid, ok := s.interner.Lookup(candidate); ok {
			if existing, taken := s.byName[nameKey{parent: parent, name: cid}]; taken && existing != self {
				continue
			}
		}
		if n > firstSuffix {
			s.freeSuffix[key] = n
		}
		return candidate
	}
	return base + "_" + ids.NewNodeID().String()[:8]
}

const firstSuffix = 2

// suffixKey names the children of one parent that share a base name: Bullet, Bullet_2, Bullet_3.
type suffixKey struct {
	parent NodeHandle
	base   string
}

// splitSuffix reads the number uniqueName appended to a name.
func splitSuffix(name string) (base string, n int, ok bool) {
	i := strings.LastIndexByte(name, '_')
	if i <= 0 || i+1 == len(name) || len(name)-i > 8 || name[i+1] == '0' {
		return "", 0, false
	}
	for _, c := range []byte(name[i+1:]) {
		if c < '0' || c > '9' {
			return "", 0, false
		}
		n = n*10 + int(c-'0')
	}
	return name[:i], n, n >= firstSuffix
}

// releaseSuffix makes the number of a freed name the next one to try. The entry goes with the lowest number, so none outlives the nodes that share the name.
func (s *Scene) releaseSuffix(parent NodeHandle, name strs.StringID) {
	if len(s.freeSuffix) == 0 {
		return
	}
	base, n, ok := splitSuffix(s.interner.String(name))
	if !ok {
		return
	}
	key := suffixKey{parent: parent, base: base}
	if n >= s.freeSuffix[key] {
		return
	}
	if n == firstSuffix {
		delete(s.freeSuffix, key)
		return
	}
	s.freeSuffix[key] = n
}

func (s *Scene) insertNameIndex(h NodeHandle, n *nodeData) {
	if n.name == strs.Empty {
		return
	}
	s.invalidateSnapshotIndex()
	s.byName[nameKey{parent: n.parent, name: n.name}] = h
}

func (s *Scene) removeNameIndex(h NodeHandle, n *nodeData) {
	key := nameKey{parent: n.parent, name: n.name}
	if existing, ok := s.byName[key]; ok && existing == h {
		s.invalidateSnapshotIndex()
		delete(s.byName, key)
		s.releaseSuffix(n.parent, n.name)
	}
}

func (s *Scene) Parent(h NodeHandle) NodeHandle {
	n, ok := s.nodes.Get(h)
	if !ok {
		return NodeHandle{}
	}
	return n.parent
}

func (s *Scene) FirstChild(h NodeHandle) NodeHandle {
	n, ok := s.nodes.Get(h)
	if !ok {
		return NodeHandle{}
	}
	return n.firstChild
}

func (s *Scene) NextSibling(h NodeHandle) NodeHandle {
	n, ok := s.nodes.Get(h)
	if !ok {
		return NodeHandle{}
	}
	return n.nextSib
}

func (s *Scene) PrevSibling(h NodeHandle) NodeHandle {
	n, ok := s.nodes.Get(h)
	if !ok {
		return NodeHandle{}
	}
	return n.prevSib
}

func (s *Scene) ChildCount(h NodeHandle) int {
	n, ok := s.nodes.Get(h)
	if !ok {
		return 0
	}
	return int(n.childCount)
}

func (s *Scene) Children(h NodeHandle, fn func(NodeHandle) bool) {
	n, ok := s.nodes.Get(h)
	if !ok {
		return
	}
	for c := n.firstChild; !c.IsZero(); {
		child, ok := s.nodes.Get(c)
		if !ok {
			return
		}
		next := child.nextSib
		if !fn(c) {
			return
		}
		c = next
	}
}

func (s *Scene) Child(parent NodeHandle, name string) NodeHandle {
	id, ok := s.interner.Lookup(name)
	if !ok {
		return NodeHandle{}
	}
	return s.byName[nameKey{parent: parent, name: id}]
}

func (s *Scene) Find(from NodeHandle, path string) NodeHandle {
	if path == "" {
		return from
	}
	cur := from
	if path[0] == '/' {
		cur = s.root
		path = path[1:]
		if path == "" {
			return cur
		}
	}
	for path != "" {
		part := path
		if i := strings.IndexByte(path, '/'); i >= 0 {
			part, path = path[:i], path[i+1:]
		} else {
			path = ""
		}
		switch part {
		case "", ".":
			continue
		case "..":
			cur = s.Parent(cur)
		default:
			cur = s.Child(cur, part)
		}
		if cur.IsZero() {
			return NodeHandle{}
		}
	}
	return cur
}

func (s *Scene) Path(h NodeHandle) string {
	if h == s.root {
		return "/"
	}
	var parts []string
	for cur := h; !cur.IsZero() && cur != s.root; {
		parts = append(parts, s.Name(cur))
		cur = s.Parent(cur)
	}
	var sb strings.Builder
	for i := len(parts) - 1; i >= 0; i-- {
		sb.WriteByte('/')
		sb.WriteString(parts[i])
	}
	return sb.String()
}

// PrepareRenames validates names for one owner-thread commit. Recheck revision before Apply and notify after all commits.
func (s *Scene) PrepareRenames(nodes []NodeHandle, name string) (apply func() func(), ok bool) {
	events := make([]Event, 0, len(nodes))
	parents := make(map[NodeHandle]bool, len(nodes))
	for _, h := range nodes {
		n, alive := s.node(h)
		if !alive || n.has(flagPendingDestroy) || name == "" || parents[n.parent] || s.uniqueName(n.parent, name, h) != name {
			return nil, false
		}
		parents[n.parent] = true
		events = append(events, Event{Kind: EvNodeRenamed, Node: h, ID: n.id})
	}
	return func() func() {
		for _, ev := range events {
			n, _ := s.node(ev.Node)
			s.rename(ev.Node, n, name)
		}
		return func() {
			for _, ev := range events {
				if s.ID(ev.Node) == ev.ID && s.Name(ev.Node) == name {
					s.emit(ev)
				}
			}
		}
	}, true
}

// Label names a node for a report: its path, or the start of its ID when it is gone.
func (s *Scene) Label(id ids.NodeID) string {
	if h := s.Handle(id); !h.IsZero() && s.IsAlive(h) {
		return s.Path(h)
	}
	return id.String()[:8]
}

// ChildIndex returns the position of h among its siblings, or -1.
func (s *Scene) ChildIndex(h NodeHandle) int {
	i, idx := 0, -1
	s.Children(s.Parent(h), func(c NodeHandle) bool {
		if c == h {
			idx = i
			return false
		}
		i++
		return true
	})
	return idx
}

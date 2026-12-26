package shapes2d

import (
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
)

// BoundsFilter restricts geometry extraction to contours intersecting a node-local or chunk AABB.
type BoundsFilter struct {
	Min mathx.Vec2
	Max mathx.Vec2
}

// BoundedProvider is an optional extension for spatial/chunk-bounded providers such as Tilemap2D.
type BoundedProvider interface {
	Provider
	AppendBounded(node ids.NodeID, key string, bounds BoundsFilter, dst *Buffer) error
}

// OneWayMeta carries optional one-way surface direction and filter metadata for tile/authored contours.
type OneWayMeta struct {
	Enabled bool
	Normal  mathx.Vec2
}

type providerEntry struct {
	id       string
	order    int
	provider Provider
}

// Registry combines world geometry providers in deterministic order.
type Registry struct {
	entries []providerEntry
	closed  bool
}

func NewRegistry() *Registry {
	return &Registry{}
}

// Register adds or replaces a named Provider in the world registry.
func (r *Registry) Register(id string, order int, p Provider) {
	if r == nil || id == "" || p == nil {
		return
	}
	for i := range r.entries {
		if r.entries[i].id == id {
			r.entries[i].order = order
			r.entries[i].provider = p
			r.sort()
			return
		}
	}
	r.entries = append(r.entries, providerEntry{id: id, order: order, provider: p})
	r.sort()
}

// Unregister removes a named Provider from the world registry.
func (r *Registry) Unregister(id string) {
	if r == nil {
		return
	}
	for i := range r.entries {
		if r.entries[i].id == id {
			r.entries = slices.Delete(r.entries, i, i+1)
			return
		}
	}
}

func (r *Registry) Close() {
	if r == nil {
		return
	}
	r.closed = true
	clear(r.entries)
	r.entries = r.entries[:0]
}

func (r *Registry) sort() {
	slices.SortStableFunc(r.entries, func(a, b providerEntry) int {
		if a.order != b.order {
			return a.order - b.order
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
}

// Append queries registered providers and rolls back dst on budget or topology errors.
func (r *Registry) Append(node ids.NodeID, key string, dst *Buffer) error {
	if r == nil || r.closed {
		return ErrClosed
	}
	if dst == nil {
		return ErrBuffer
	}
	if len(r.entries) == 0 {
		return ErrMissingNode
	}
	origContours := len(dst.Contours)
	origPoints := len(dst.Points)
	foundNode := false
	foundKey := key == ""

	for i := range r.entries {
		beforeC := len(dst.Contours)
		err := r.entries[i].provider.Append(node, key, dst)
		switch err {
		case nil:
			foundNode = true
			if len(dst.Contours) > beforeC {
				foundKey = true
			}
		case ErrMissingNode:
			continue
		case ErrMissingShape:
			foundNode = true
			continue
		default:
			dst.Contours = dst.Contours[:origContours]
			dst.Points = dst.Points[:origPoints]
			return err
		}
	}
	if !foundNode {
		return ErrMissingNode
	}
	if !foundKey {
		return ErrMissingShape
	}
	return nil
}

// AppendBounded queries all registered providers within bounds.
func (r *Registry) AppendBounded(node ids.NodeID, key string, bounds BoundsFilter, dst *Buffer) error {
	if r == nil || r.closed {
		return ErrClosed
	}
	if dst == nil {
		return ErrBuffer
	}
	if len(r.entries) == 0 {
		return ErrMissingNode
	}
	origContours := len(dst.Contours)
	origPoints := len(dst.Points)
	foundNode := false
	foundKey := key == ""

	for i := range r.entries {
		beforeC := len(dst.Contours)
		var err error
		if bp, ok := r.entries[i].provider.(BoundedProvider); ok {
			err = bp.AppendBounded(node, key, bounds, dst)
		} else {
			err = r.entries[i].provider.Append(node, key, dst)
		}
		switch err {
		case nil:
			foundNode = true
			if len(dst.Contours) > beforeC {
				foundKey = true
			}
		case ErrMissingNode:
			continue
		case ErrMissingShape:
			foundNode = true
			continue
		default:
			dst.Contours = dst.Contours[:origContours]
			dst.Points = dst.Points[:origPoints]
			return err
		}
	}
	if !foundNode {
		return ErrMissingNode
	}
	if !foundKey {
		return ErrMissingShape
	}
	return nil
}

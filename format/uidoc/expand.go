package uidoc

import (
	"crypto/sha256"
	"fmt"

	"go.akarpov.ru/aego/core/ids"
)

// Source returns the prepared artifact for an immutable asset revision.
type Source interface {
	UIDocument(ids.AssetID) ([]byte, bool)
}

// Placement is in paint order. Parent is -1 for the root of the screen.
type Placement struct {
	Document       ids.AssetID
	Domain         string
	Namespace, Key ElementID
	Parent         int
	Element        Element
	theme          *ThemeSheet
}

type Template struct {
	Root   *Document
	Items  []Placement
	Bytes  int
	inputs []inputRevision
}

type inputRevision struct {
	id     ids.AssetID
	digest [sha256.Size]byte
}

// Current checks the root and all expanded sources when the asset mount changes.
func (t *Template) Current(src Source) bool {
	if t == nil || src == nil {
		return false
	}
	for _, in := range t.inputs {
		b, ok := src.UIDocument(in.id)
		if !ok || len(b) > MaxArtifact || sha256.Sum256(b) != in.digest {
			return false
		}
	}
	return true
}

type size struct{ count, depth int }

// Expand validates the complete include graph before allocating a single placement.
func Expand(id ids.AssetID, src Source) (*Template, error) {
	if id.IsZero() || src == nil {
		return nil, fmt.Errorf("UI document source or identity missing")
	}
	docs := map[ids.AssetID]*Document{}
	sizes := map[ids.AssetID]size{}
	total := 0
	var inputs []inputRevision
	var measure func(ids.AssetID, int) (size, error)
	measure = func(asset ids.AssetID, level int) (size, error) {
		if level > MaxDepth {
			return size{}, fmt.Errorf("UI include depth exceeds %d at %s", MaxDepth, asset)
		}
		if s, ok := sizes[asset]; ok {
			return s, nil
		}
		if docs[asset] != nil {
			return size{}, fmt.Errorf("UI include cycle at %s", asset)
		}
		if len(docs) >= MaxDocuments {
			return size{}, fmt.Errorf("more than %d included UI documents", MaxDocuments)
		}
		data, ok := src.UIDocument(asset)
		if !ok {
			return size{}, fmt.Errorf("missing UI document %s", asset)
		}
		if len(data) > MaxBytes-total {
			return size{}, fmt.Errorf("UI assets exceed %d bytes at %s", MaxBytes, asset)
		}
		total += len(data)
		d, err := Decode(data, asset.String())
		if err != nil {
			return size{}, err
		}
		docs[asset] = d
		if !d.Theme.IsZero() {
			if _, err := measure(d.Theme, level+1); err != nil {
				return size{}, fmt.Errorf("theme of %s: %w", asset, err)
			}
			d.Styles.base = &docs[d.Theme].Styles
		}
		inputs = append(inputs, inputRevision{asset, sha256.Sum256(data)})
		var walk func(ElementID, int) (size, error)
		walk = func(key ElementID, depth int) (size, error) {
			e, _ := d.Lookup(key)
			s := size{1, 1}
			for _, child := range e.Children {
				sub, err := walk(child, depth+1)
				if err != nil {
					return size{}, err
				}
				s.count += sub.count
				s.depth = max(s.depth, 1+sub.depth)
				if s.count > MaxExpanded {
					return size{}, fmt.Errorf("expanded UI exceeds %d elements at %s/%s", MaxExpanded, asset, key)
				}
			}
			if !e.Include.IsZero() {
				sub, err := measure(e.Include, level+depth)
				if err != nil {
					return size{}, err
				}
				s.count += sub.count
				s.depth += sub.depth
			}
			if s.depth > MaxDepth || s.count > MaxExpanded {
				return size{}, fmt.Errorf("expanded UI exceeds depth or item limit at %s/%s", asset, key)
			}
			return s, nil
		}
		s, err := walk(d.Root, 1)
		if err == nil {
			sizes[asset] = s
		}
		return s, err
	}
	s, err := measure(id, 1)
	if err != nil {
		return nil, err
	}
	t := &Template{Root: docs[id], Bytes: total, inputs: inputs, Items: make([]Placement, 0, s.count)}
	var emit func(ids.AssetID, ElementID, ElementID, int)
	emit = func(doc ids.AssetID, key, ns ElementID, parent int) {
		e, _ := docs[doc].Lookup(key)
		i := len(t.Items)
		identity := ids.DeriveNodeID(ns, key)
		t.Items = append(t.Items, Placement{Document: doc, Domain: docs[doc].Domain, Namespace: ns, Key: identity, Parent: parent, Element: e, theme: &docs[doc].Styles})
		for _, child := range e.Children {
			emit(doc, child, ns, i)
		}
		if !e.Include.IsZero() {
			emit(e.Include, docs[e.Include].Root, ids.DeriveNodeID(identity, ElementID(e.Include)), i)
		}
	}
	emit(id, t.Root.Root, ElementID(id), -1)
	var top, bottom bool
	for i := range t.Items {
		r := t.Items[i].Element.Appearance.CaptionRegion
		if r == "" {
			continue
		}
		if (r == "top" && top) || (r == "bottom" && bottom) {
			return nil, fmt.Errorf("multiple caption labels for region %s", r)
		}
		if r == "top" {
			top = true
		} else {
			bottom = true
		}
	}
	return t, nil
}

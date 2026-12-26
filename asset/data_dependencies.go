package asset

import (
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

// DataDependencies returns stable asset references from a data or table document.
func DataDependencies(doc *aetext.Node, owner ids.AssetID) []ids.AssetID {
	deps := map[ids.AssetID]bool{}
	collectDataRefs(doc, deps)
	// Data documents also accept the base ID as a quoted string.
	if base, ok := doc.Attr("base"); doc.Head == "data" && ok && base.Kind == aetext.VString {
		if id, err := ids.ParseAssetID(base.Str); err == nil && !id.IsZero() {
			deps[id] = true
		}
	}
	delete(deps, owner)
	list := make([]ids.AssetID, 0, len(deps))
	for id := range deps {
		list = append(list, id)
	}
	slices.SortFunc(list, func(a, b ids.AssetID) int { return strings.Compare(a.String(), b.String()) })
	return list
}

func collectDataRefs(n *aetext.Node, out map[ids.AssetID]bool) {
	for _, f := range n.Attrs {
		collectDataValue(f.Value, out)
	}
	for _, f := range n.Fields {
		collectDataValue(f.Value, out)
	}
	for _, b := range n.Blocks {
		collectDataRefs(b, out)
	}
}

func collectDataValue(v aetext.Value, out map[ids.AssetID]bool) {
	switch v.Kind {
	case aetext.VAsset:
		if id, err := ids.ParseAssetID(v.Str); err == nil && !id.IsZero() {
			out[id] = true
		}
	case aetext.VList:
		for _, item := range v.List {
			collectDataValue(item, out)
		}
	case aetext.VStruct:
		for _, f := range v.Obj {
			collectDataValue(f.Value, out)
		}
	}
}

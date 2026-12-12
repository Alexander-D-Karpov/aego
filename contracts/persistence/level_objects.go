package persistence

import (
	"fmt"

	"aego/core/ids"
	"aego/format/aetext"
)

// ValidateLevelObjects checks the part of a visited level that can be verified
// before its scene is loaded. Parent spawn references follow capture preorder.
func ValidateLevelObjects(objects *aetext.Node) error {
	if objects == nil || objects.Head != "objects" {
		return fmt.Errorf("invalid saved level object list")
	}
	seen := make(map[ids.NodeID]bool, len(objects.Blocks))
	for _, n := range objects.Blocks {
		id, err := ids.ParseNodeID(n.Label)
		if _, exists := seen[id]; err != nil || id.IsZero() || exists {
			return fmt.Errorf("invalid or duplicate saved level object %q", n.Label)
		}
		switch n.Head {
		case "authored":
			seen[id] = false
		case "spawned":
			prefab, _ := n.Field("prefab")
			asset, err := ids.ParseAssetID(prefab.Str)
			if prefab.Kind != aetext.VAsset || err != nil || asset.IsZero() {
				return fmt.Errorf("missing prefab for level object %s", id)
			}
			parent, _ := n.Field("parent")
			switch parent.Kind {
			case aetext.VNode:
				node, err := ids.ParseNodeID(parent.Str)
				if err != nil || node.IsZero() {
					return fmt.Errorf("invalid authored parent for level object %s", id)
				}
			case aetext.VStruct:
				var spawn, path bool
				for _, f := range parent.Obj {
					switch f.Name {
					case "spawn":
						pid, err := ids.ParseNodeID(f.Value.Str)
						if spawn || f.Value.Kind != aetext.VString || err != nil || !seen[pid] {
							return fmt.Errorf("unknown parent spawn for level object %s", id)
						}
						spawn = true
					case "path":
						if path || f.Value.Kind != aetext.VString {
							return fmt.Errorf("invalid parent path for level object %s", id)
						}
						path = true
					}
				}
				if !spawn || !path {
					return fmt.Errorf("incomplete parent reference for level object %s", id)
				}
			default:
				return fmt.Errorf("missing parent for level object %s", id)
			}
			seen[id] = true
		default:
			return fmt.Errorf("unknown saved level object kind %q", n.Head)
		}
	}
	return nil
}

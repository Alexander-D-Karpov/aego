package upgrade

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
)

func typeName(value aetext.Value) string {
	kinds := [...]string{aetext.VInt: "int", aetext.VFloat: "float", aetext.VBool: "bool", aetext.VString: "string", aetext.VColor: "color", aetext.VIdent: "identifier", aetext.VAsset: "asset", aetext.VNode: "node", aetext.VList: "list", aetext.VStruct: "struct"}
	if int(value.Kind) >= len(kinds) {
		return "unknown"
	}
	return kinds[value.Kind]
}

func diff(section *module.Section, a, b *aetext.Node) ([]Change, error) {
	id := section.ID
	before, after := map[string]aetext.Value{}, map[string]aetext.Value{}
	var walk func(string, *aetext.Node, map[string]aetext.Value)
	walk = func(path string, n *aetext.Node, out map[string]aetext.Value) {
		for _, attr := range n.Attrs {
			out[path+"/@"+attr.Name] = attr.Value
		}
		for _, f := range n.Fields {
			out[path+"/"+f.Name] = f.Value
		}
		counts := map[string]int{}
		for _, child := range n.Blocks {
			tag := child.Label
			if tag == "" {
				if f, ok := child.Field("name"); ok {
					tag = strings.Trim(aetext.FormatValue(f), "\"")
				}
			}
			key := child.Head
			if tag != "" {
				key += "[" + tag + "]"
			}
			counts[key]++
			if counts[key] > 1 {
				key += fmt.Sprintf("#%d", counts[key])
			}
			walk(path+"/"+key, child, out)
		}
	}
	walk(id, a, before)
	walk(id, b, after)
	var changes []Change
	for _, move := range section.Moves {
		oldPath, newPath := id+"/"+move.From, id+"/"+move.To
		x, was := before[oldPath]
		y, has := after[newPath]
		if !was {
			continue
		}
		if _, retained := after[oldPath]; retained {
			continue
		}
		if _, collision := before[newPath]; collision || !has || move.From == "" || move.To == "" {
			return nil, fmt.Errorf("invalid section move from %q to %q", oldPath, newPath)
		}
		changes = append(changes, Change{Kind: "move", FromPath: oldPath, Path: newPath, BeforeType: typeName(x), AfterType: typeName(y), Before: aetext.FormatValue(x), After: aetext.FormatValue(y)})
		delete(before, oldPath)
		delete(after, newPath)
	}
	var paths []string
	for k := range before {
		paths = append(paths, k)
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			paths = append(paths, k)
		}
	}
	slices.Sort(paths)
	for _, k := range paths {
		x, was := before[k]
		y, has := after[k]
		c := Change{Path: k, Kind: "edit"}
		if was {
			c.BeforeType = typeName(x)
			c.Before = aetext.FormatValue(x)
		}
		if has {
			c.AfterType = typeName(y)
			c.After = aetext.FormatValue(y)
		}
		switch {
		case !was:
			c.Kind = "add"
		case !has:
			c.Kind = "remove"
		case x.Kind != y.Kind:
			c.Kind = "type"
		case c.Before == c.After:
			continue
		case x.Kind == aetext.VAsset || x.Kind == aetext.VNode:
			c.Kind = "reference"
		}
		changes = append(changes, c)
	}
	return changes, nil
}

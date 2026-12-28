package content

import (
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/runtime/bundle"
)

func readManifest(raw []byte) (*bundle.Data, error) {
	d, err := bundle.DecodeData(raw, bundle.ManifestFile)
	if err != nil {
		return nil, err
	}
	if err := checkLoadOrder(d); err != nil {
		return nil, err
	}
	return d, nil
}

type packageLink struct{ from, to *asset.Entry }

// A scene reference is a load boundary. Only prepared dependencies needed before activation impose package order.
func checkLoadOrder(d *bundle.Data) error {
	if len(d.Packages) < 2 {
		return nil
	}
	names := make([]string, 0, len(d.Packages))
	byPath := map[string]string{}
	for _, p := range d.Packages {
		names = append(names, p.ID)
		for _, path := range p.Paths {
			byPath[path] = p.ID
		}
	}
	slices.Sort(names)
	owner := map[*asset.Entry]string{}
	d.Index.Each(func(e *asset.Entry) {
		if primary, ok := e.Artifact(e.Kind); ok {
			owner[e] = byPath[strings.TrimPrefix(primary.Path, bundle.Scheme+"://")]
		}
	})
	graph := map[string]map[string]packageLink{}
	d.Index.Each(func(e *asset.Entry) {
		src := owner[e]
		if src == "" {
			return
		}
		for _, dep := range e.Deps {
			other, ok := d.Index.Lookup(dep)
			if !ok || other.Kind == asset.ArtScene {
				continue
			}
			dst := owner[other]
			if dst == src || dst == "" {
				continue
			}
			if graph[src] == nil {
				graph[src] = map[string]packageLink{}
			}
			old, exists := graph[src][dst]
			if !exists || asset.CompareID(e.ID, old.from.ID) < 0 || e.ID == old.from.ID && asset.CompareID(dep, old.to.ID) < 0 {
				graph[src][dst] = packageLink{e, other}
			}
		}
	})
	var stack []string
	done := map[string]bool{}
	var visit func(string) error
	visit = func(src string) error {
		if done[src] {
			return nil
		}
		if at := slices.Index(stack, src); at >= 0 {
			var causes []string
			for i := at; i < len(stack); i++ {
				from, to := stack[i], src
				if i+1 < len(stack) {
					to = stack[i+1]
				}
				edge := graph[from][to]
				causes = append(causes, fmt.Sprintf("%s (%s) requires %s (%s)", from, edge.from.ID, to, edge.to.ID))
			}
			return fmt.Errorf("package load cycle: %s. Move the shared inputs into one package or remove a required reference", strings.Join(causes, ", "))
		}
		stack = append(stack, src)
		for _, next := range names {
			if _, ok := graph[src][next]; ok {
				if err := visit(next); err != nil {
					return err
				}
			}
		}
		stack = stack[:len(stack)-1]
		done[src] = true
		return nil
	}
	for _, name := range names {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

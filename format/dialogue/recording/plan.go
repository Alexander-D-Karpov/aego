package recording

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
)

type File struct {
	Name string
	Clip ids.AssetID
}

type Change struct {
	LineID, Locale, Take, File string
	Status                     string
}

type Plan struct {
	Changes []Change
	Adds    int
	next    map[string][]dialogue.Take
	source  [32]byte
}

// Preview treats exported text as a receipt. It never imports translated text into the graph.
func Preview(g *dialogue.Graph, current, returned []Row, files []File) (*Plan, error) {
	if g == nil || len(current) > MaxRows || len(returned) > MaxRows || len(files) > MaxRows {
		return nil, fmt.Errorf("recording import budget exceeded")
	}
	p := &Plan{next: make(map[string][]dialogue.Take), source: g.Revision()}
	expected := map[[2]string]Row{}
	for _, r := range current {
		expected[[2]string{r.LineID, r.Locale}] = r
	}
	type identity [3]string
	names := map[string][]File{}
	used := map[string]bool{}
	counts := map[identity]int{}
	references := map[string]int{}
	for _, file := range files {
		if file.Name == "" || file.Name != path.Base(file.Name) || file.Clip.IsZero() {
			return nil, fmt.Errorf("invalid recording file %q", file.Name)
		}
		name := strings.ToLower(file.Name)
		names[name] = append(names[name], file)
	}
	for _, r := range returned {
		counts[identity{r.LineID, r.Locale, r.Take}]++
		references[strings.ToLower(r.File)]++
	}
	for _, r := range returned {
		row := Change{LineID: r.LineID, Locale: r.Locale, Take: r.Take, File: r.File}
		old, ok := expected[[2]string{r.LineID, r.Locale}]
		name := strings.ToLower(r.File)
		used[name] = true
		candidates := names[name]
		switch {
		case !ok || r.Graph != old.Graph || r.Key != old.Key:
			row.Status = "unknown"
		case counts[identity{r.LineID, r.Locale, r.Take}] != 1 || len(candidates) > 1 || references[name] != 1:
			row.Status = "ambiguous"
		case old.State != locales.Ready || old.Revision == 0 || old.Text == "" || r.Source != old.Source || r.Revision != old.Revision || r.Text != old.Text || r.Role != old.Role || r.Emotion != old.Emotion || r.Notes != old.Notes:
			row.Status = "stale"
		case len(candidates) == 0:
			row.Status = "missing"
		default:
			list, changed := p.next[r.LineID]
			if !changed {
				list = g.Takes(r.LineID)
			}
			candidate := dialogue.Take{Language: r.Locale, ID: r.Take, Clip: candidates[0].Clip, Revision: r.Revision, Active: r.Active}
			for _, t := range list {
				if t.Language != r.Locale {
					continue
				}
				if t.Active {
					candidate.Active = false
				}
				if t.ID == r.Take {
					switch {
					case t.Clip != candidate.Clip:
						row.Status = "protected"
					case t.Revision != r.Revision:
						row.Status = "stale"
					default:
						row.Status = "unchanged"
					}
					break
				}
			}
			if row.Status == "" {
				list = append(list, candidate)
				tmp := &aetext.Node{Head: "line"}
				if err := dialogue.SetTakes(tmp, list); err != nil {
					return nil, err
				}
				p.next[r.LineID] = list
				p.Adds++
				row.Status = "add"
			}
		}
		p.Changes = append(p.Changes, row)
	}
	for _, f := range files {
		if !used[strings.ToLower(f.Name)] {
			p.Changes = append(p.Changes, Change{File: f.Name, Status: "extra"})
		}
	}
	slices.SortStableFunc(p.Changes, func(a, b Change) int { return strings.Compare(a.File, b.File) })
	return p, nil
}

// Apply returns a separate source revision, ready for one document history operation.
func (p *Plan) Apply(root *aetext.Node) (*aetext.Node, error) {
	if p == nil || root == nil {
		return nil, fmt.Errorf("missing recording plan or source")
	}
	d, err := dialogue.Parse(aetext.Write(root), "recording")
	if err != nil {
		return nil, err
	}
	if d.Graph().Revision() != p.source {
		return nil, fmt.Errorf("graph changed after reviewing the voice assignments")
	}
	result := root.Clone()
	for _, n := range result.Blocks {
		id, _ := n.Attr("id")
		if takes, ok := p.next[id.Str]; ok {
			if err = dialogue.SetTakes(n, takes); err != nil {
				return nil, err
			}
		}
	}
	if _, err = dialogue.Parse(aetext.Write(result), "recording"); err != nil {
		return nil, err
	}
	return result, nil
}

// Package upgrade previews registered section migrations and verifies a copy before publishing a project.
package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/app/assembly/builtin"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/bind"
)

type Plan struct {
	ID          string   `json:"id,omitempty"`
	Format      int      `json:"format"`
	Project     string   `json:"project"`
	Version     int      `json:"version"`
	Inputs      []File   `json:"inputs"`
	Steps       []Step   `json:"steps"`
	Preserved   []string `json:"preserved,omitempty"`
	Before      string   `json:"before"`
	After       string   `json:"after"`
	BackupBytes int64    `json:"backupBytes"`
	CopyBytes   int64    `json:"copyBytes"`
	result      []byte
}

type File struct {
	Path  string      `json:"path"`
	Bytes int64       `json:"bytes"`
	SHA   string      `json:"sha256"`
	Mode  os.FileMode `json:"mode"`
}

type Step struct {
	Owner   string   `json:"owner"`
	ID      string   `json:"section"`
	From    int      `json:"from"`
	To      int      `json:"to"`
	Line    int      `json:"line"`
	Changes []Change `json:"changes"`
}
type Change struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

func hash(data []byte) string {
	d := sha256.Sum256(data)
	return hex.EncodeToString(d[:])
}

func Preview(ctx context.Context, root string) (*Plan, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	files, raw, err := inventory(ctx, abs)
	if err != nil {
		return nil, err
	}
	p, err := project.Decode(abs, raw)
	if err != nil {
		return nil, err
	}
	pending, err := pipeline.SourceRecoveryStatus(p)
	if err != nil {
		return nil, err
	}
	if pending != nil {
		return nil, errors.New("resolve pending source recovery before upgrading")
	}
	sections, err := loadSections(p)
	if err != nil {
		return nil, err
	}
	plan := &Plan{Format: 1, Version: p.Version, Project: p.Module, Before: hash(raw), Inputs: files, Steps: []Step{}}
	if p.Icon != "" && !slices.ContainsFunc(files, func(f File) bool { return f.Path == p.Icon }) {
		return nil, fmt.Errorf("project icon %q is not part of the source inventory", p.Icon)
	}
	for _, f := range files {
		plan.BackupBytes += f.Bytes
	}
	if err := plan.convert(p, sections); err != nil {
		return nil, err
	}
	plan.result, err = p.EncodeChecked()
	if err != nil {
		return nil, err
	}
	plan.After = hash(plan.result)
	plan.CopyBytes = plan.BackupBytes + int64(len(plan.result)-len(raw))
	data, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	plan.ID = hash(data)
	return plan, ctx.Err()
}

func loadSections(p *project.Project) (*module.Sections, error) {
	types, err := assembly.NewTypes()
	if err != nil {
		return nil, err
	}
	man, err := builtin.Default().Load(types, bind.New(), assembly.Options{})
	if err != nil {
		return nil, err
	}
	return man.LoadSections(p.Block, project.CoreBlocks...)
}

// NeedsReview reads only the settings document. Inventory and staging belong to the explicit review.
func NeedsReview(root string) (bool, error) {
	name := filepath.Join(root, project.FileName)
	st, err := os.Lstat(name)
	if err != nil {
		return false, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxProject {
		return false, errors.New("invalid or oversized project.aego")
	}
	p, err := project.Load(root)
	if err != nil {
		return false, err
	}
	if p.Native {
		return false, nil
	}
	sections, err := loadSections(p)
	if err != nil {
		return false, err
	}
	var pl Plan
	if err := pl.convert(p, sections); err != nil {
		return false, err
	}
	return len(pl.Steps) > 0, nil
}

func (pl *Plan) convert(p *project.Project, sections *module.Sections) error {
	owners := map[string]*module.Section{}
	for _, s := range sections.List() {
		for _, h := range s.Heads() {
			owners[h] = s
		}
	}
	seen := map[string]bool{}
	for _, n := range p.Extra {
		s := owners[n.Head]
		if s == nil {
			pl.Preserved = append(pl.Preserved, n.Head)
			continue
		}
		if seen[s.ID] {
			return fmt.Errorf("multiple settings blocks for %s", s.ID)
		}
		seen[s.ID] = true
		from := 1
		if v, ok := n.Attr(module.VersionAttr); ok {
			from = int(v.Int)
		}
		if s.ID == n.Head && from == s.Version {
			continue
		}
		updated, err := sections.Encode(s.ID, nil)
		if err != nil {
			return err
		}
		verified, err := sections.Decode(s.ID, updated)
		if err != nil {
			return err
		}
		live, _ := sections.Get(s.ID)
		if !sections.Same(s.ID, live, verified) {
			return fmt.Errorf("%s changed meaning after conversion", s.ID)
		}
		step := Step{Owner: s.Owner, ID: s.ID, From: from, To: s.Version, Line: n.Pos.Line}
		if n.Head != s.ID {
			step.Changes = append(step.Changes, Change{Path: s.ID, Kind: "rename", Before: n.Head, After: s.ID})
		}
		step.Changes = append(step.Changes, diff(s.ID, n, updated)...)
		pl.Steps = append(pl.Steps, step)
		p.ReplaceBlock(updated, s.Heads()...)
	}
	return nil
}

func diff(id string, a, b *aetext.Node) []Change {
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
	var changes []Change
	for _, k := range paths {
		x, was := before[k]
		y, has := after[k]
		c := Change{Path: k, Kind: "edit"}
		if was {
			c.Before = aetext.FormatValue(x)
		}
		if has {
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
	return changes
}

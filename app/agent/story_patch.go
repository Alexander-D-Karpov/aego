package agent

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"

	media "go.akarpov.ru/aego/core/mediatime"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/sequence"
	"go.akarpov.ru/aego/scene/mutate"
)

type storyEdit struct {
	Language, Take                                         string
	Cues                                                   []string
	Op, ID, Parent, Source, Field, Value, Delta, At, NewID string
}

var storyField = regexp.MustCompile("^[a-zA-Z_][a-zA-Z_0-9]*$")

func storyFind(root *aetext.Node, id string) (*aetext.Node, *aetext.Node, error) {
	if id == "" {
		return root, nil, nil
	}
	var node, parent *aetext.Node
	count := 0
	var visit func(*aetext.Node)
	visit = func(n *aetext.Node) {
		for _, b := range n.Blocks {
			if storyID(b) == id {
				node, parent = b, n
				count++
			}
			visit(b)
		}
	}
	visit(root)
	if count != 1 {
		return nil, nil, fmt.Errorf("expected one block with ID %q, found %d", id, count)
	}
	return node, parent, nil
}

func (e storyEdit) apply(root *aetext.Node) (mutate.Change, error) {
	var change mutate.Change
	target := e.ID
	if e.Op == "insert" {
		if e.ID != "" {
			return change, fmt.Errorf("insert uses parent and source with its own ID")
		}
		target = e.Parent
	} else if e.Parent != "" {
		return change, fmt.Errorf("parent is only used for insert")
	}
	n, parent, err := storyFind(root, target)
	if err != nil {
		return change, err
	}
	for _, b := range []*aetext.Node{n, parent} {
		if b == nil || b.Head != "track" {
			continue
		}
		locked, _ := b.Field("locked")
		if locked.Bool && !(b == n && e.Field == "locked" && (e.Op == "set" || e.Op == "remove")) {
			return change, fmt.Errorf("track %s is locked", storyID(b))
		}
	}
	change = mutate.Change{Op: e.Op, Node: target, Path: e.Field}
	switch e.Op {
	case "insert":
		child, err := aetext.ParseLimited([]byte(e.Source), "insert", aetext.Limits{MaxDepth: 10, MaxItems: 32768})
		if err != nil {
			return change, err
		}
		if storyID(child) == "" || (n != root && parent != root) {
			return change, fmt.Errorf("insert requires a block ID and a valid nesting depth")
		}
		n.Blocks = append(n.Blocks, child)
		change.Node = storyID(child)
		change.Path = target
		change.After = string(aetext.Write(child))
	case "set", "remove":
		if e.Field == "" && e.Op == "remove" {
			if parent == nil {
				return change, fmt.Errorf("cannot remove document root")
			}
			change.Before = string(aetext.Write(n))
			index := slices.Index(parent.Blocks, n)
			parent.Blocks = slices.Delete(parent.Blocks, index, index+1)
			break
		}
		if !storyField.MatchString(e.Field) || e.Field == "id" {
			return change, fmt.Errorf("invalid field %q", e.Field)
		}
		before, ok := n.Field(e.Field)
		if ok {
			change.Before = aetext.FormatValue(before)
		}
		if e.Op == "remove" {
			if !n.RemoveField(e.Field) {
				return change, fmt.Errorf("no field %q on %q", e.Field, target)
			}
			break
		}
		literal, err := storyLiteral(e.Value)
		if err != nil {
			return change, err
		}
		n.SetField(e.Field, literal)
		change.After = aetext.FormatValue(literal)
	case "activate", "shift":
		if n.Head != "line" {
			return change, fmt.Errorf("expected dialogue line")
		}
		if e.Op == "activate" {
			change.Path = "takes"
		} else {
			change.Path = "captions"
		}
		val, _ := n.Field(change.Path)
		change.Before = aetext.FormatValue(val)
		if e.Op == "activate" {
			err = dialogue.ActivateTake(n, e.Language, e.Take)
		} else {
			d, parseErr := storyTick(e.Delta)
			if parseErr != nil {
				return change, parseErr
			}
			err = dialogue.ShiftCaptions(n, e.Cues, d)
		}
		if err != nil {
			return change, err
		}
		val, _ = n.Field(change.Path)
		change.After = aetext.FormatValue(val)
	case "move", "split":
		if e.Op == "move" && root.Head == "sequence" && parent == root && n.Head == "marker" {
			d, err := storyTick(e.Delta)
			if err != nil {
				return change, err
			}
			at, _ := n.Field("at")
			next, err := media.Tick(at.Int).Add(d)
			if err != nil {
				return change, err
			}
			var before, after bytes.Buffer
			for _, m := range sequence.MarkerGroup(root, n) {
				before.Write(aetext.Write(m))
				m.SetField("at", aetext.Int(int64(next)))
				after.Write(aetext.Write(m))
			}
			change.Path = "at"
			change.Before, change.After = before.String(), after.String()
			break
		}
		if root.Head != "sequence" || n.Head != "clip" || parent == nil || parent.Head != "track" {
			return change, fmt.Errorf("expected a sequence clip")
		}
		change.Before = string(aetext.Write(n))
		if e.Op == "move" {
			d, err := storyTick(e.Delta)
			if err != nil {
				return change, err
			}
			clip, err := sequence.ReadClip(n)
			if err != nil {
				return change, err
			}
			window, err := clip.Window.Move(d)
			if err != nil {
				return change, err
			}
			sequence.WriteWindow(n, window)
			change.After = string(aetext.Write(n))
		} else {
			if e.NewID == "" {
				return change, fmt.Errorf("split needs newId")
			}
			at, err := storyTick(e.At)
			if err != nil {
				return change, err
			}
			right, err := sequence.SplitClip(n, at, e.NewID)
			if err != nil {
				return change, err
			}
			index := slices.Index(parent.Blocks, n)
			parent.Blocks = slices.Insert(parent.Blocks, index+1, right)
			change.After = string(aetext.Write(n)) + string(aetext.Write(right))
		}
	default:
		return change, fmt.Errorf("unknown story edit %q", e.Op)
	}
	return change, nil
}

func (s *Session) storyPatch(a Args) (*Output, error) {
	ext, err := storyExtension(a)
	if err != nil {
		return nil, err
	}
	v, err := s.editing(a, ext)
	if err != nil {
		return nil, err
	}
	edits, err := parseChanges[storyEdit](a.Str("edits"))
	if err != nil {
		return nil, err
	}
	root, err := aetext.ParseLimited(v.data, v.Path, aetext.Limits{MaxItems: 1 << 20, MaxDepth: 12})
	if err != nil {
		return nil, err
	}
	out := &Output{Value: v}
	size := 0
	for i, e := range edits {
		change, err := e.apply(root)
		if err != nil {
			return nil, fmt.Errorf("edit %d: %w", i+1, err)
		}
		size += len(change.Before) + len(change.After)
		if size > 8<<20 {
			return nil, fmt.Errorf("story diff exceeds 8 MiB")
		}
		out.Changes = append(out.Changes, change)
	}
	after := aetext.Write(root)
	if ext == storyGraph {
		doc, err := dialogue.Parse(after, v.Path)
		if err == nil {
			err = s.checkDialogue(v, doc)
		}
		if err != nil {
			return nil, err
		}
	} else {
		doc, err := sequence.Parse(after, v.Path)
		if err != nil {
			return nil, err
		}
		if _, err = s.linkStory(v, doc); err != nil {
			return nil, err
		}
	}
	if _, err = s.Pipeline.Preview(v.Path, after, s.sourceOverlay); err != nil {
		return nil, err
	}
	return s.publishInterface(a, v, after, out)
}

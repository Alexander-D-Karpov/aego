package project

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.akarpov.ru/aego/format/aetext"
)

// All clones share this immutable source and its decoded baseline.
type originalDocument struct {
	raw   string
	model *aetext.Node
}
type patch struct {
	start, end int
	text       string
}
type documentEditor struct {
	spans   map[aetext.Pos]aetext.Span
	edits   []patch
	newline string
}

func (p *Project) Encode() []byte {
	data, err := p.EncodeChecked()
	if err != nil {
		return aetext.Write(p.model())
	}
	return data
}

// EncodeChecked changes only owned fields. Untouched values may have been implicit in the source.
func (p *Project) EncodeChecked() ([]byte, error) {
	next := p.model()
	if p.original == nil {
		return aetext.Write(next), nil
	}
	raw := []byte(p.original.raw)
	before := p.original.model
	if bytes.Equal(aetext.Write(before), aetext.Write(next)) {
		return raw, nil
	}
	doc, spans, err := aetext.ParseSource(raw, FileName, projectLimits)
	if err != nil {
		return nil, err
	}
	edit := documentEditor{spans: spans, newline: "\n"}
	if bytes.Contains(raw, []byte("\r\n")) {
		edit.newline = "\r\n"
	}
	if err := edit.visit(doc, before, next, 0); err != nil {
		return nil, err
	}
	slices.SortStableFunc(edit.edits, func(a, b patch) int { return a.start - b.start })
	var out bytes.Buffer
	at := 0
	for _, e := range edit.edits {
		if e.start < at || e.end < e.start || e.end > len(raw) {
			return nil, errors.New("ambiguous project source edit")
		}
		out.Write(raw[at:e.start])
		out.WriteString(e.text)
		at = e.end
	}
	out.Write(raw[at:])
	back, err := Decode(p.Root, out.Bytes())
	if err != nil {
		return nil, err
	}
	if back.Revision() != p.Revision() {
		return nil, errors.New("project edit could not preserve the requested settings")
	}
	return out.Bytes(), nil
}

func (e *documentEditor) insert(s aetext.Span, depth int, text string) {
	indent := strings.Repeat("  ", depth)
	text = strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", e.newline+indent+"  ")
	e.edits = append(e.edits, patch{s.End - 1, s.End - 1, "  " + text + e.newline + indent})
}

func (e *documentEditor) fields(src, old, next *aetext.Node, depth int) error {
	seen := map[string]bool{}
	for _, list := range [][]aetext.Field{old.Fields, next.Fields} {
		for _, f := range list {
			if seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			prev, was := old.Field(f.Name)
			val, has := next.Field(f.Name)
			value := aetext.FormatValue(val)
			if was == has && aetext.FormatValue(prev) == value {
				continue
			}
			found := false
			for _, live := range src.Fields {
				if live.Name != f.Name {
					continue
				}
				span, ok := e.spans[live.Pos]
				if found || !ok {
					return fmt.Errorf("ambiguous project field %s.%s", src.Head, f.Name)
				}
				found = true
				start := span.Body
				if !has {
					start = span.Start
					value = ""
				}
				e.edits = append(e.edits, patch{start, span.End, value})
			}
			if has && !found {
				e.insert(e.spans[src.Pos], depth, f.Name+"="+value)
			}
		}
	}
	return nil
}

type sectionKey struct{ head, label string }

func key(b *aetext.Node) sectionKey { return sectionKey{b.Head, b.Label} }

func (e *documentEditor) visit(src, old, next *aetext.Node, depth int) error {
	if err := e.fields(src, old, next, depth); err != nil {
		return err
	}
	if depth > 0 && next.Head == "window" {
		return nil
	}
	oldByKey := map[sectionKey][]*aetext.Node{}
	liveByKey := map[sectionKey][]*aetext.Node{}
	for _, b := range old.Blocks {
		oldByKey[key(b)] = append(oldByKey[key(b)], b)
	}
	for _, b := range src.Blocks {
		liveByKey[key(b)] = append(liveByKey[key(b)], b)
	}
	// A section renamed by its owner keeps its position among unregistered sections.
	if len(old.Blocks) == len(next.Blocks) {
		for i, b := range next.Blocks {
			prev := old.Blocks[i]
			from, to := key(prev), key(b)
			if from == to || len(liveByKey[to]) != 0 || len(oldByKey[to]) != 0 || len(liveByKey[from]) != 1 || len(oldByKey[from]) != 1 {
				continue
			}
			if slices.ContainsFunc(next.Blocks, func(n *aetext.Node) bool { return key(n) == from }) {
				continue
			}
			liveByKey[to] = liveByKey[from]
			delete(liveByKey, from)
		}
	}
	for _, b := range next.Blocks {
		k := key(b)
		var prev, live *aetext.Node
		if entries := oldByKey[k]; len(entries) > 0 {
			prev, oldByKey[k] = entries[0], entries[1:]
		}
		if entries := liveByKey[k]; len(entries) > 0 {
			live, liveByKey[k] = entries[0], entries[1:]
		}
		if prev != nil && bytes.Equal(aetext.Write(prev), aetext.Write(b)) {
			continue
		}
		if live == nil {
			e.insert(e.spans[src.Pos], depth, string(aetext.Write(b)))
			continue
		}
		if b.Head == "window" && prev != nil {
			if err := e.visit(live, prev, b, depth+1); err != nil {
				return err
			}
			continue
		}
		span := e.spans[live.Pos]
		text := strings.TrimSuffix(string(aetext.Write(b)), "\n")
		text = strings.ReplaceAll(text, "\n", e.newline+"  ")
		e.edits = append(e.edits, patch{span.Start, span.End, text})
	}
	for k, list := range liveByKey {
		for i, b := range list {
			if i >= len(oldByKey[k]) {
				continue
			}
			span := e.spans[b.Pos]
			e.edits = append(e.edits, patch{span.Start, span.End, ""})
		}
	}
	return nil
}

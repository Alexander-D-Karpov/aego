package aetext

import (
	"bytes"
	"strconv"
)

// ParseAssetLocations records the first byte inside each quoted asset ID, in source order per ID.
func ParseAssetLocations(data []byte, name string, limits Limits) (*Node, map[string][]Pos, error) {
	p := parser{lex: newLexer(data, name), limits: limits, assetPositions: make(map[string][]Pos)}
	doc, err := p.parse()
	if err != nil {
		return nil, nil, err
	}
	return doc, p.assetPositions, nil
}

// assetLiterals passes byte spans of complete asset arguments, including the quotes.
func assetLiterals(data []byte, name string, visit func(string, int, int) bool) error {
	l := newLexer(data, name)
	var id string
	var start, end, state int
	for {
		l.skipSpace()
		off := l.off
		t, err := l.next()
		if err != nil {
			return err
		}
		if t.kind == tokEOF {
			return nil
		}
		switch {
		case t.kind == tokIdent && t.text == "asset":
			state = 1
		case state == 1 && t.kind == tokPunct && t.text == "(":
			state = 2
		case state == 2 && t.kind == tokString:
			id, start, end, state = t.text, off, l.off, 3
		case state == 3 && t.kind == tokPunct && t.text == ")":
			if !visit(id, start, end) {
				return nil
			}
			state = 0
		default:
			state = 0
		}
	}
}

// AssetAt also works when the source after the cursor is still being typed.
func AssetAt(data []byte, off int) string {
	if off < 0 || off >= len(data) {
		return ""
	}
	var result string
	_ = assetLiterals(data, "", func(id string, start, end int) bool {
		if off >= start && off < end {
			result = id
		}
		return off >= end
	})
	return result
}

func ReplaceAssetIDs(data []byte, name, from, to string) ([]byte, error) {
	var out bytes.Buffer
	last := 0
	err := assetLiterals(data, name, func(id string, start, end int) bool {
		if id == from {
			out.Write(data[last:start])
			out.WriteString(strconv.Quote(to))
			last = end
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	if last == 0 {
		return data, nil
	}
	if _, err := ParseLimited(data, name, Limits{MaxDepth: 512, MaxItems: 1 << 22}); err != nil {
		return nil, err
	}
	out.Write(data[last:])
	return out.Bytes(), nil
}

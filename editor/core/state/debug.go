package state

import (
	"encoding/hex"
	"io/fs"
	"path"
	"strings"

	"go.akarpov.ru/aego/format/aetext"
)

type Breakpoint struct {
	File           string
	Line, Column   int
	Condition, Log string
	Disabled       bool
	Every          int
	Anchor, Source [32]byte
}

func validBreakpoint(p Breakpoint) bool {
	return fs.ValidPath(p.File) && !strings.ContainsAny(p.File, "\\:\x00") && path.Ext(p.File) == ".aes" && len(p.File) <= 1024 &&
		p.Line > 0 && p.Line <= 1<<24 && p.Column >= 0 && p.Column <= 1<<24 && p.Every >= 0 && p.Every <= 1<<30 && len(p.Condition) <= 256 && len(p.Log) <= 512
}

func (s *Editor) writeDebug(root *aetext.Node) {
	if s.BreakOnFault {
		root.Fields = append(root.Fields, aetext.Field{Name: "breakOnFault", Value: aetext.Bool(true)})
	}
	for _, p := range s.Breakpoints[:min(len(s.Breakpoints), 512)] {
		if !validBreakpoint(p) {
			continue
		}
		n := &aetext.Node{Head: "breakpoint", Label: p.File, Fields: []aetext.Field{
			{Name: "line", Value: aetext.Int(int64(p.Line))},
			{Name: "column", Value: aetext.Int(int64(p.Column))},
			{Name: "disabled", Value: aetext.Bool(p.Disabled)},
			{Name: "every", Value: aetext.Int(int64(p.Every))},
			{Name: "condition", Value: aetext.String(p.Condition)},
			{Name: "log", Value: aetext.String(p.Log)},
		}}
		if p.Anchor != [32]byte{} {
			n.Fields = append(n.Fields, aetext.Field{Name: "anchor", Value: aetext.String(hex.EncodeToString(p.Anchor[:]))}, aetext.Field{Name: "source", Value: aetext.String(hex.EncodeToString(p.Source[:]))})
		}
		root.Blocks = append(root.Blocks, n)
	}
}

func (s *Editor) readDebug(root *aetext.Node) {
	if v, ok := root.Field("breakOnFault"); ok {
		s.BreakOnFault = v.Bool
	}
	root.EachBlock("breakpoint", func(n *aetext.Node) {
		if len(s.Breakpoints) >= 512 {
			return
		}
		p := Breakpoint{File: n.Label}
		for _, f := range n.Fields {
			switch f.Name {
			case "line":
				p.Line = int(f.Value.AsInt())
			case "column":
				p.Column = int(f.Value.AsInt())
			case "disabled":
				p.Disabled = f.Value.Bool
			case "every":
				p.Every = int(f.Value.AsInt())
			case "anchor", "source":
				dst := &p.Anchor
				if f.Name == "source" {
					dst = &p.Source
				}
				if len(f.Value.Str) != 64 {
					return
				}
				if _, err := hex.Decode(dst[:], []byte(f.Value.Str)); err != nil {
					return
				}
			case "condition":
				p.Condition = f.Value.Str
			case "log":
				p.Log = f.Value.Str
			}
		}
		if validBreakpoint(p) {
			s.Breakpoints = append(s.Breakpoints, p)
		}
	})
}

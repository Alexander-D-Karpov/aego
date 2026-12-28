package debugger

import (
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
)

type Statement struct {
	File      string `json:"file"`
	Function  string `json:"function"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	EndLine   int    `json:"endLine"`
	EndColumn int    `json:"endColumn"`
}

type Page struct {
	Generation string      `json:"generation"`
	Statements []Statement `json:"statements"`
	Next       int         `json:"next,omitempty"`
}

// Statements pages the executable locations from the loaded generation, even when an editor buffer has moved on.
func (s *Session) Statements(file string, offset int) (Page, error) {
	page := Page{Generation: strconv.FormatUint(s.Generation, 10), Statements: []Statement{}}
	if offset < 0 || len(file) > 4096 || file != "" && (!strings.HasSuffix(file, ".aes") || path.Clean(file) != file || strings.HasPrefix(file, "/") || strings.HasPrefix(file, "../") || strings.ContainsAny(file, ":\\")) {
		return Page{}, errors.New("expected a project-relative .aes path and nonnegative offset")
	}
	const size = 128
	skip := offset
	for _, mod := range s.program {
		for i := range mod.Functions {
			fn := &mod.Functions[i]
			if fn.Symbols == nil || file != "" && fn.File != file {
				continue
			}
			if skip >= len(fn.Symbols.Points) {
				skip -= len(fn.Symbols.Points)
				continue
			}
			for _, pt := range fn.Symbols.Points[skip:] {
				if len(page.Statements) == size {
					page.Next = offset + size
					return page, nil
				}
				page.Statements = append(page.Statements, Statement{fn.File, fn.Name, pt.Line, pt.Column, pt.EndLine, pt.EndColumn})
			}
			skip = 0
		}
	}
	return page, nil
}

type Location struct {
	Node     string `json:"node,omitempty"`
	Host     string `json:"host,omitempty"`
	Function string `json:"function"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Source   string `json:"source"`
	Call     string `json:"call"`
}

type Stack struct {
	Time       *StopTime  `json:"time,omitempty"`
	Stop       string     `json:"stop"`
	Generation string     `json:"generation"`
	Reason     string     `json:"reason"`
	Frames     []Location `json:"frames"`
	Truncated  bool       `json:"truncated,omitempty"`
}

func (s *Session) Stack() (Stack, error) {
	if !s.Waiting() {
		return Stack{}, errors.New("script is not stopped")
	}
	st := s.Stopped()
	out := Stack{Time: st.Time, Stop: strconv.FormatUint(st.ID, 10), Generation: strconv.FormatUint(st.Generation, 10), Reason: st.Reason}
	for _, f := range st.Stack {
		if len(out.Frames) == 128 {
			out.Truncated = true
			break
		}
		out.Frames = append(out.Frames, Location{Node: f.Node, Host: f.Host, Function: f.Function, File: f.File, Line: f.Line, Column: f.Point.Column, Source: fmt.Sprintf("%x", f.SourceHash), Call: strconv.FormatUint(f.Call, 10)})
	}
	return out, nil
}

// Put resolves a line to a concrete statement before it changes a breakpoint.
func (s *Session) Put(b Breakpoint) (Position, error) {
	if len(b.Condition) > 256 || len(b.Log) > 512 {
		return Position{}, errors.New("breakpoint text exceeds limit")
	}
	fn, pc := locate(b.Position, s.program)
	if fn == nil {
		return Position{}, errors.New("no executable statement at this position")
	}
	pt, ok := fn.Symbols.At(pc)
	if !ok {
		return Position{}, errors.New("statement unavailable")
	}
	b.Column = pt.Column
	for i, old := range s.Points {
		if old.Position == b.Position || old.Bound && s.sameStatement(old.Position, b.Position) {
			b.Position = old.Position
			return b.Position, s.Configure(i, b)
		}
	}
	if len(s.Points) >= 512 {
		return Position{}, errors.New("breakpoint limit reached")
	}
	s.Points = append(s.Points, Breakpoint{Position: b.Position, Condition: b.Condition, Log: b.Log, Every: b.Every, Disabled: b.Disabled})
	s.rebind()
	return b.Position, nil
}

func (s *Session) ClearAt(pos Position) error {
	idx := -1
	for i, old := range s.Points {
		if old.Position == pos || pos.Column == 0 && old.File == pos.File && old.Line == pos.Line {
			if idx != -1 {
				return errors.New("multiple breakpoints on this line, specify column")
			}
			idx = i
		}
	}
	if idx == -1 {
		return errors.New("unknown breakpoint")
	}
	s.Points = append(s.Points[:idx], s.Points[idx+1:]...)
	s.rebind()
	return nil
}

// MovePoint keeps the settings but starts the hit count at the new statement.
func (s *Session) MovePoint(from Position, line int) error {
	return s.MovePointSource(from, line, [32]byte{})
}

func (s *Session) MovePointSource(from Position, line int, source [32]byte) error {
	i := s.PointIndex(from)
	if i < 0 || line < 1 || line > 1<<24 {
		return errors.New("invalid breakpoint position")
	}
	b := s.Points[i]
	if b.Line == line {
		return nil
	}
	target := Position{File: b.File, Line: line}
	if s.PointIndex(target) >= 0 {
		return errors.New("target already has a breakpoint")
	}
	b.Position = target
	b.Source, b.Anchor, b.Hits = source, [32]byte{}, 0
	b.Moved = true
	s.Points[i] = b
	s.rebind()
	return nil
}

package compiler

import (
	"crypto/sha256"

	"go.akarpov.ru/aego/script/bytecode"
	"go.akarpov.ru/aego/script/source"
)

func (c *fn) initSymbols() {
	if !c.u.opt.Debug || c.u.opt.Sources == nil {
		return
	}
	id := c.f.Decl.Sp.File
	if c.u.sources == nil {
		c.u.sources = make(map[source.FileID]*bytecode.DebugSource)
	}
	s := c.u.sources[id]
	if s == nil {
		data := c.u.opt.Sources.Source(id)
		s = &bytecode.DebugSource{Hash: sha256.Sum256(data), Text: string(data)}
		c.u.sources[id] = s
	}
	c.symbols = &bytecode.Symbols{Source: s}
}

func (c *fn) point(sp source.Span) {
	if c.symbols == nil || !sp.Valid() {
		return
	}
	pc := c.b.PC()
	points := c.symbols.Points
	if n := len(points); n > 0 {
		if points[n-1].PC == pc {
			points = points[:n-1]
		} else {
			points[n-1].EndPC = pc
		}
	}
	line, col := c.u.opt.Sources.LineCol(sp.File, sp.Start)
	endLine, endCol := c.u.opt.Sources.LineCol(sp.File, sp.End)
	var anchor [32]byte
	if src := c.u.opt.Sources.Source(sp.File); sp.Start < sp.End && uint64(sp.End) <= uint64(len(src)) {
		h := sha256.New()
		h.Write([]byte(funcName(c.f)))
		h.Write([]byte{0})
		h.Write(src[sp.Start:sp.End])
		h.Sum(anchor[:0])
	}
	c.symbols.Points = append(points, bytecode.Point{Anchor: anchor, PC: pc, Start: sp.Start, End: sp.End, Line: line, Column: col, EndLine: endLine, EndColumn: endCol, Depth: c.depth})
}

func (c *fn) local(name, typ string, r int) {
	if name != "_" {
		c.symbols.Locals = append(c.symbols.Locals, bytecode.Local{Name: name, Type: typ, Reg: r, Start: c.b.PC(), End: -1, Depth: c.depth})
	}
}

func (c *fn) scope() int {
	if c.symbols == nil {
		return 0
	}
	c.depth++
	return len(c.symbols.Locals)
}

func (c *fn) endScope(mark int) {
	if c.symbols == nil {
		return
	}
	for i := mark; i < len(c.symbols.Locals); i++ {
		if l := &c.symbols.Locals[i]; l.End < 0 {
			l.End = c.b.PC()
		}
	}
	c.depth--
}

func (c *fn) finishSymbols() {
	if c.symbols == nil {
		return
	}
	c.endScope(0)
	if p := c.symbols.Points; len(p) > 0 {
		p[len(p)-1].EndPC = c.b.PC()
	}
}

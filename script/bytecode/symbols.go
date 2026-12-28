package bytecode

import "sort"

type DebugSource struct {
	Hash [32]byte
	Text string `json:"-"`
}

// Symbols belong to a compiled editor generation and are omitted from AESB.
type Symbols struct {
	Source *DebugSource
	Points []Point
	Locals []Local
}

type Point struct {
	Anchor                           [32]byte
	PC, EndPC                        int
	Start, End                       uint32
	Line, Column, EndLine, EndColumn int
	Depth                            int
}

type Local struct {
	Name, Type             string
	Reg, Start, End, Depth int
}

func (s *Symbols) At(pc int) (Point, bool) {
	if s != nil {
		i := sort.Search(len(s.Points), func(i int) bool { return s.Points[i].PC > pc }) - 1
		if i >= 0 && pc < s.Points[i].EndPC {
			return s.Points[i], true
		}
	}
	return Point{}, false
}

func (s *Symbols) SourceHash() [32]byte {
	if s == nil || s.Source == nil {
		return [32]byte{}
	}
	return s.Source.Hash
}

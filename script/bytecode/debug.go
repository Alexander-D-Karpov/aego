package bytecode

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io/fs"
	"strings"
)

// Debug images pair a normal AESB module with its statement ranges. Source text stays in the editor.
const debugMagic = "AESD\x01"
const maxDebugBytes = 32 << 20

var errDebugImage = errors.New("invalid script debug image")

func EncodeDebug(m *Module) ([]byte, error) {
	code := Encode(m)
	if len(code) > maxDebugBytes {
		return nil, errDebugImage
	}
	w := &writer{b: []byte(debugMagic)}
	w.uv(len(code))
	w.b = append(w.b, code...)
	for i := range m.Functions {
		f := &m.Functions[i]
		s := f.Symbols
		if s == nil || s.Source == nil || !fs.ValidPath(f.File) || strings.ContainsAny(f.File, ":\\") {
			return nil, errDebugImage
		}
		w.b = append(w.b, s.Source.Hash[:]...)
		w.uv(len(s.Points))
		for _, p := range s.Points {
			w.b = append(w.b, p.Anchor[:]...)
			w.uv(p.PC)
			w.uv(p.EndPC)
			w.u32(p.Start)
			w.u32(p.End)
			w.u32(uint32(p.Line))
			w.u32(uint32(p.Column))
			w.u32(uint32(p.EndLine))
			w.u32(uint32(p.EndColumn))
			w.u32(uint32(p.Depth))
		}
		w.uv(len(s.Locals))
		for _, l := range s.Locals {
			w.str(l.Name)
			w.str(l.Type)
			w.uv(l.Reg)
			w.uv(l.Start)
			w.uv(l.End)
			w.u32(uint32(l.Depth))
		}
		if len(w.b) > maxDebugBytes-sha256.Size {
			return nil, errDebugImage
		}
	}
	sum := sha256.Sum256(w.b)
	return append(w.b, sum[:]...), nil
}

func DecodeDebug(data []byte) (*Module, error) {
	if len(data) > maxDebugBytes || len(data) <= len(debugMagic)+sha256.Size || string(data[:len(debugMagic)]) != debugMagic {
		return nil, errDebugImage
	}
	raw := data[:len(data)-sha256.Size]
	sum := sha256.Sum256(raw)
	if !bytes.Equal(sum[:], data[len(raw):]) {
		return nil, errDebugImage
	}
	r := reader{b: raw, off: len(debugMagic)}
	m, err := Decode(r.take(r.uv()))
	if err != nil {
		return nil, err
	}
	for i := range m.Functions {
		f := &m.Functions[i]
		if !fs.ValidPath(f.File) || strings.ContainsAny(f.File, ":\\") {
			return nil, errDebugImage
		}
		s := &Symbols{Source: &DebugSource{}}
		copy(s.Source.Hash[:], r.take(sha256.Size))
		end := 0
		for n := r.count(); n > 0; n-- {
			var p Point
			copy(p.Anchor[:], r.take(sha256.Size))
			p.PC, p.EndPC = r.uv(), r.uv()
			p.Start, p.End = r.u32(), r.u32()
			p.Line, p.Column = int(r.u32()), int(r.u32())
			p.EndLine, p.EndColumn = int(r.u32()), int(r.u32())
			p.Depth = int(r.u32())
			if r.err != nil || p.PC < end || p.PC >= p.EndPC || p.EndPC > len(f.Code) || p.Start > p.End || p.Line < 1 || p.Column < 1 || p.EndLine < p.Line || p.EndColumn < 1 || p.Depth < 0 {
				return nil, errDebugImage
			}
			end = p.EndPC
			s.Points = append(s.Points, p)
		}
		for n := r.count(); n > 0; n-- {
			l := Local{Name: r.str(), Type: r.str(), Reg: r.uv(), Start: r.uv(), End: r.uv(), Depth: int(r.u32())}
			if r.err != nil || l.Name == "" || l.Start > l.End || l.End > len(f.Code) || l.Reg >= int(f.Registers) || l.Depth < 0 {
				return nil, errDebugImage
			}
			s.Locals = append(s.Locals, l)
		}
		f.Symbols = s
	}
	if r.err != nil || r.off != len(raw) {
		return nil, errDebugImage
	}
	return m, nil
}

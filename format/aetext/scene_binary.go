package aetext

import (
	"crypto/sha256"
	"encoding/binary"
	"math"

	"go.akarpov.ru/aego/core/errs"
)

const (
	SceneFormatVersion = 1
	aescMagic          = "AESC"
	aescVersion        = 1
	maxAESCSize        = 32 << 20
)

func IsAESC(data []byte) bool {
	return len(data) >= 40 && string(data[:4]) == aescMagic
}

// EncodeAESC compiles a parsed scene or prefab AST with a trailing integrity hash.
func EncodeAESC(root *Node) []byte {
	buf := make([]byte, 0, 4096)
	buf = append(buf, aescMagic...)
	buf = binary.LittleEndian.AppendUint16(buf, aescVersion)
	buf = binary.LittleEndian.AppendUint16(buf, uint16(SceneFormatVersion))
	buf = writeAESCNode(buf, root)
	sum := sha256.Sum256(buf)
	return append(buf, sum[:]...)
}

func writeAESCNode(buf []byte, n *Node) []byte {
	le := binary.LittleEndian
	putStr := func(s string) {
		buf = le.AppendUint32(buf, uint32(len(s)))
		buf = append(buf, s...)
	}
	putStr(n.Head)
	putStr(n.Label)
	buf = writeAESCFields(buf, n.Attrs)
	buf = writeAESCFields(buf, n.Fields)
	buf = le.AppendUint32(buf, uint32(len(n.Blocks)))
	for _, b := range n.Blocks {
		buf = writeAESCNode(buf, b)
	}
	return buf
}

func writeAESCFields(buf []byte, fields []Field) []byte {
	le := binary.LittleEndian
	buf = le.AppendUint32(buf, uint32(len(fields)))
	for _, f := range fields {
		buf = le.AppendUint32(buf, uint32(len(f.Name)))
		buf = append(buf, f.Name...)
		buf = writeAESCValue(buf, f.Value)
	}
	return buf
}

func writeAESCValue(buf []byte, v Value) []byte {
	le := binary.LittleEndian
	buf = append(buf, byte(v.Kind))
	switch v.Kind {
	case VInt:
		buf = le.AppendUint64(buf, uint64(v.Int))
	case VFloat:
		buf = le.AppendUint64(buf, math.Float64bits(v.Float))
		if v.Single {
			buf = append(buf, 1)
		} else {
			buf = append(buf, 0)
		}
	case VBool:
		if v.Bool {
			buf = append(buf, 1)
		} else {
			buf = append(buf, 0)
		}
	case VString, VAsset, VNode:
		buf = le.AppendUint32(buf, uint32(len(v.Str)))
		buf = append(buf, v.Str...)
	case VIdent:
		buf = le.AppendUint32(buf, uint32(len(v.Ident)))
		buf = append(buf, v.Ident...)
	case VColor:
		buf = le.AppendUint32(buf, v.Color)
	case VList:
		buf = le.AppendUint32(buf, uint32(len(v.List)))
		for _, item := range v.List {
			buf = writeAESCValue(buf, item)
		}
	case VStruct:
		buf = writeAESCFields(buf, v.Obj)
	}
	return buf
}

// DecodeAESC decodes a compiled scene or prefab without invoking the text parser.
func DecodeAESC(b []byte, name string) (*Node, error) {
	if len(b) < 40 || len(b) > maxAESCSize || string(b[:4]) != aescMagic {
		return nil, errs.New(errs.SceneIOParse, "invalid AESC binary scene header")
	}
	var want [32]byte
	copy(want[:], b[len(b)-32:])
	if sha256.Sum256(b[:len(b)-32]) != want {
		return nil, errs.New(errs.SceneIOParse, "AESC binary scene checksum mismatch")
	}
	le := binary.LittleEndian
	ver := le.Uint16(b[4:6])
	fmtVer := le.Uint16(b[6:8])
	if ver != aescVersion || int(fmtVer) > SceneFormatVersion {
		return nil, errs.New(errs.SceneIOVersion, "unsupported AESC binary scene version")
	}
	payload := b[8 : len(b)-32]
	at := 0
	bad := false
	items := 256 * 1024

	take := func(n int) []byte {
		if bad || n < 0 || at+n > len(payload) {
			bad = true
			return nil
		}
		out := payload[at : at+n]
		at += n
		return out
	}
	readU32 := func() uint32 {
		if s := take(4); s != nil {
			return le.Uint32(s)
		}
		return 0
	}
	readU64 := func() uint64 {
		if s := take(8); s != nil {
			return le.Uint64(s)
		}
		return 0
	}
	readStr := func() string {
		n := int(readU32())
		if n < 0 || n > maxAESCSize {
			bad = true
			return ""
		}
		return string(take(n))
	}

	var readNode func(depth int) *Node
	var readFields func(depth int) []Field
	var readValue func(depth int) Value

	readFields = func(depth int) []Field {
		n := int(readU32())
		if bad || depth > 64 || n < 0 || n > items {
			bad = true
			return nil
		}
		items -= n
		out := make([]Field, n)
		for i := range out {
			out[i].Name = readStr()
			out[i].Value = readValue(depth + 1)
		}
		return out
	}

	readValue = func(depth int) Value {
		if bad || depth > 64 || items <= 0 {
			bad = true
			return Value{}
		}
		items--
		kb := take(1)
		if kb == nil {
			return Value{}
		}
		v := Value{Kind: ValueKind(kb[0])}
		switch v.Kind {
		case VInt:
			v.Int = int64(readU64())
		case VFloat:
			v.Float = math.Float64frombits(readU64())
			sb := take(1)
			v.Single = sb != nil && sb[0] == 1
		case VBool:
			bb := take(1)
			v.Bool = bb != nil && bb[0] == 1
		case VString, VAsset, VNode:
			v.Str = readStr()
		case VIdent:
			v.Ident = readStr()
		case VColor:
			v.Color = readU32()
		case VList:
			n := int(readU32())
			if n < 0 || n > items {
				bad = true
				return v
			}
			v.List = make([]Value, n)
			for i := range v.List {
				v.List[i] = readValue(depth + 1)
			}
		case VStruct:
			v.Obj = readFields(depth + 1)
		default:
			bad = true
		}
		return v
	}

	readNode = func(depth int) *Node {
		if bad || depth > 64 || items <= 0 {
			bad = true
			return nil
		}
		items--
		n := &Node{Head: readStr(), Label: readStr()}
		n.Attrs = readFields(depth + 1)
		n.Fields = readFields(depth + 1)
		bc := int(readU32())
		if bc < 0 || bc > items {
			bad = true
			return n
		}
		n.Blocks = make([]*Node, bc)
		for i := range n.Blocks {
			n.Blocks[i] = readNode(depth + 1)
		}
		return n
	}

	root := readNode(0)
	if bad || at != len(payload) || root == nil {
		return nil, errs.New(errs.SceneIOParse, "truncated or malformed AESC binary scene")
	}
	return root, nil
}

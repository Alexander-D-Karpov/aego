package vm

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

func (m *Machine) describe(typ string, v Value) string {
	switch typ {
	case "int":
		return strconv.FormatInt(v.Int(), 10)
	case "float":
		return strconv.FormatFloat(float64(v.Float()), 'g', -1, 32)
	case "bool":
		return strconv.FormatBool(v.Bool())
	case "string":
		if s, ok := m.Str(v); ok {
			if len(s) > 256 {
				n := 256
				for n > 0 && !utf8.RuneStart(s[n]) {
					n--
				}
				s = s[:n] + "…"
			}
			return strconv.Quote(s)
		}
	case "Vec2", "Vec3", "Vec4", "Color":
		n := 4
		if typ == "Vec2" {
			n = 2
		} else if typ == "Vec3" {
			n = 3
		}
		var parts [4]string
		for i := range n {
			parts[i] = strconv.FormatFloat(float64(v.Lane(i)), 'g', -1, 32)
		}
		return "(" + strings.Join(parts[:n], ", ") + ")"
	}
	if v.IsZero() {
		return "nil"
	}
	if strings.HasPrefix(typ, "[]") {
		return "len=" + strconv.Itoa(v.Len())
	}
	return "<" + typ + ">"
}

func (m *Machine) truncated(typ string, v Value) bool {
	if typ != "string" {
		return false
	}
	s, ok := m.Str(v)
	return !ok || len(s) > 256
}

package shader

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const SHD009 = "SHD009"

// Diag keeps a precise line when known; no invented column is exposed.
type Diag struct {
	Code    string
	File    string
	Line    int
	Msg     string
	Backend string
	Stage   string
	Variant uint32
	AssetID string
	RawLog  string
}

func (d Diag) Error() string {
	if d.Line > 0 {
		return fmt.Sprintf("%s:%d: %s: %s", d.File, d.Line, d.Code, d.Msg)
	}
	return fmt.Sprintf("%s: %s: %s", d.File, d.Code, d.Msg)
}

// Drivers use both path:line(column): and path(line):, sometimes with a severity or drive prefix.
func colonLocation(line string) (string, string, bool) {
	for _, prefix := range []string{"ERROR:", "WARNING:", ""} {
		src, ok := strings.CutPrefix(line, prefix)
		if !ok {
			continue
		}
		src = strings.TrimLeft(src, " \t\r\f")
		if len(src) >= 2 && src[1] == ':' && ('a' <= src[0] && src[0] <= 'z' || 'A' <= src[0] && src[0] <= 'Z') {
			if n, msg, ok := colonFields(src[2:]); ok {
				return n, msg, true
			}
		}
		if n, msg, ok := colonFields(src); ok {
			return n, msg, true
		}
	}
	return "", "", false
}

func colonFields(s string) (string, string, bool) {
	_, tail, _ := strings.Cut(s, ":")
	location, msg, ok := strings.Cut(tail, ":")
	if !ok {
		return "", "", false
	}
	line, column, hasColumn := strings.Cut(location, "(")
	if hasColumn {
		digits, closed := strings.CutSuffix(column, ")")
		if !closed || !decimalDigits(digits) {
			return "", "", false
		}
	}
	return line, msg, decimalDigits(line)
}

func parenLocation(s string) (string, string, bool) {
	name, tail, _ := strings.Cut(s, "(")
	if strings.Contains(name, ")") {
		return "", "", false
	}
	line, tail, _ := strings.Cut(tail, ")")
	msg, ok := strings.CutPrefix(strings.TrimLeft(tail, " \t\r\f"), ":")
	return line, msg, ok && decimalDigits(line)
}

func decimalDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func MapLog(log string, locs []Loc, files []string, code string) []Diag {
	var out []Diag
	for _, parse := range []func(string) (string, string, bool){colonLocation, parenLocation} {
		for rest := log; rest != ""; {
			line, next, _ := strings.Cut(rest, "\n")
			rest = next
			number, msg, ok := parse(strings.TrimLeft(line, " \t\r\f"))
			if !ok {
				continue
			}
			if strings.TrimLeft(msg, " \t\r\f") == "" && rest != "" {
				msg, rest, _ = strings.Cut(strings.TrimLeft(rest, " \t\r\f\n"), "\n")
			}
			n, _ := strconv.Atoi(number)
			d := Diag{Code: code, Msg: strings.TrimSpace(msg), RawLog: log}
			switch {
			case n >= 1 && n <= len(locs) && locs[n-1].File >= 0 && int(locs[n-1].File) < len(files):
				l := locs[n-1]
				d.File, d.Line = files[l.File], int(l.Line)
			case len(files) > 0:
				d.File = files[0]
			}
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

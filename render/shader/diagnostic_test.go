package shader

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestLogFormats(t *testing.T) {
	locs := []Loc{{File: 1, Line: 41}, {File: 0, Line: 13}}
	files := []string{"main", "include"}
	for _, path := range []string{"0", "", "d", "a:/job/test.frag", "1:2", "shader (1)", "0):foo", "x\\temp.frag"} {
		for _, prefix := range []string{"", "ERROR: ", "WARNING:\t", "  \t", "\n\n  ", "info: "} {
			for _, suffix := range []string{":1: bad", ":2(15): warn", "(1) : bad", "(2): bad", ":1(): invalid", ":1(a): bad", "(-1): Nope", ":0: info", "(2):\n\n message", ":2:\n   details", ":2: (1): note", ":999999999999999999999: overflow", "(1): first\r\n(1): first", "(2) no colon", ":1: c:\\src:3: error", "(1)\t:\t\r"} {
				log := prefix + path + suffix + "\n0:2: next\n0(1): last\r\n"
				want := referenceLog(log, locs, files, SHD009)
				got := MapLog(log, locs, files, SHD009)
				if !slices.Equal(want, got) {
					t.Fatalf("log %q: want %#v, got %#v", log, want, got)
				}
			}
		}
	}
}

// Keep the old driver patterns as an independent oracle outside the player.
var reLog = regexp.MustCompile(`(?m)^\s*(?:ERROR:\s*|WARNING:\s*)?(?:[A-Za-z]:)?[^:\n]*:(\d+)(?:\(\d+\))?:\s*(.*)$`)
var reParenLog = regexp.MustCompile(`(?m)^\s*[^()\n]*\((\d+)\)\s*:\s*(.*)$`)

func referenceLog(log string, locs []Loc, files []string, code string) []Diag {
	var out []Diag
	matches := reLog.FindAllStringSubmatch(log, -1)
	matches = append(matches, reParenLog.FindAllStringSubmatch(log, -1)...)
	for _, m := range matches {
		n, _ := strconv.Atoi(m[1])
		d := Diag{Code: code, Msg: strings.TrimSpace(m[2]), RawLog: log}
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
	return out
}

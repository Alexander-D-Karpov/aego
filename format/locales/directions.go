package locales

import (
	"fmt"
	"strconv"
	"strings"
)

// Command uses logical rune offsets in the final translated string.
type Command struct {
	At     int
	Kind   string
	Value  int
	Action string
}

func parseCommand(k string, open *bool) (Command, error) {
	name, arg, has := strings.Cut(k[1:], "=")
	op := Command{Kind: name}
	switch name {
	case "br", "normal", "instant":
		if !has {
			return op, nil
		}
	case "em", "/em":
		if !has && (name == "em") != *open {
			*open = !*open
			return op, nil
		}
	case "glyph":
		if symbol(arg) {
			op.Action = arg
			return op, nil
		}
	case "pause", "speed":
		if digits(arg) {
			n, err := strconv.ParseUint(arg, 10, 16)
			if err == nil && n > 0 && (name == "speed" && n <= 240 || name == "pause" && n <= 60000) {
				op.Value = int(n)
				return op, nil
			}
		}
	}
	return Command{}, fmt.Errorf("unknown, unbalanced or invalid presentation command %q", k)
}

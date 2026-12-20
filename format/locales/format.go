package locales

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	String    = "string"
	Integer   = "int64"
	Number    = "number"
	Formatted = "formatted"
	Other     = "other"
	maxText   = 65536
)

type Param struct {
	Name, Type string
	Optional   bool `json:",omitempty"`
}
type Value struct{ Type, Text string }
type Args map[string]Value

func Int(n int64) Value         { return Value{Integer, strconv.FormatInt(n, 10)} }
func Float(n float64) Value     { return Value{Number, strconv.FormatFloat(n, 'f', -1, 64)} }
func Decimal(text string) Value { return Value{Number, text} }
func Text(text string) Value    { return Value{String, text} }
func (v Value) validate() error {
	if len(v.Text) > maxText || !utf8.ValidString(v.Text) {
		return fmt.Errorf("invalid UTF-8 or value too large")
	}
	switch v.Type {
	case String, Formatted:
		return nil
	case Integer:
		_, err := strconv.ParseInt(v.Text, 10, 64)
		return err
	case Number:
		if len(v.Text) <= 350 {
			w, f, dec := strings.Cut(strings.TrimPrefix(v.Text, "-"), ".")
			if digits(w) && (!dec || digits(f)) {
				_, err := strconv.ParseFloat(v.Text, 64)
				return err
			}
		}
	}
	return fmt.Errorf("invalid %s value", v.Type)
}

func (v Value) display(lang string) string {
	if v.Type == Number {
		switch Base(lang) {
		case "ru", "pl", "fr", "de", "pt", "es", "it":
			return strings.Replace(v.Text, ".", ",", 1)
		case "ar":
			return strings.Replace(v.Text, ".", "٫", 1)
		}
	}
	return v.Text
}

// Cardinal implements CLDR 48.0 cardinal rules for plain decimal operands, without float rounding.
func Cardinal(lang string, v Value) (string, error) {
	if v.Type != Number && v.Type != Integer {
		return "", fmt.Errorf("plural operand must be numeric")
	}
	if err := v.validate(); err != nil {
		return "", err
	}
	w, f, decimal := strings.Cut(strings.TrimPrefix(v.Text, "-"), ".")
	w = strings.TrimLeft(w, "0")
	whole := strings.Trim(f, "0") == ""
	var m int
	for _, r := range w {
		m = (m*10 + int(r-'0')) % 1000000
	}
	ones, last := m%10, m%100
	switch Base(lang) {
	case "ko", "zh", "ja", "vi", "id", "th":
		return Other, nil
	case "ar":
		if whole {
			switch w {
			case "":
				return "zero", nil
			case "1":
				return "one", nil
			case "2":
				return "two", nil
			}
			if last >= 3 && last <= 10 {
				return "few", nil
			}
			if last >= 11 {
				return "many", nil
			}
		}
	case "ru", "uk", "pl":
		if !decimal {
			if Base(lang) == "pl" {
				if w == "1" {
					return "one", nil
				}
			} else if ones == 1 && last != 11 {
				return "one", nil
			}
			if ones >= 2 && ones <= 4 && (last < 12 || last > 14) {
				return "few", nil
			}
			return "many", nil
		}
	case "fr", "pt", "es", "it":
		if m == 0 && w != "" && !decimal {
			return "many", nil
		}
		switch {
		case Base(lang) == "fr" || Base(lang) == "pt" && lang != "pt-PT":
			if w == "" || w == "1" {
				return "one", nil
			}
		case Base(lang) == "es":
			if w == "1" && whole {
				return "one", nil
			}
		default:
			if w == "1" && !decimal {
				return "one", nil
			}
		}
	case "en", "de", "nl", "sv", "fi":
		if w == "1" && !decimal {
			return "one", nil
		}
	default:
		return "", fmt.Errorf("unsupported cardinal rules for %s", lang)
	}
	return Other, nil
}

type fragment struct {
	literal, param string
	command        Command
}
type Pattern []fragment

func compile(text string, params map[string]Param) (Pattern, error) {
	if len(text) > maxText || !utf8.ValidString(text) {
		return nil, fmt.Errorf("message exceeds limit or invalid UTF-8")
	}
	used := map[string]bool{}
	var open bool
	var out Pattern
	var buf strings.Builder
	for i := 0; i < len(text); {
		b := text[i]
		if b != '{' && b != '}' {
			buf.WriteByte(b)
			i++
			continue
		}
		if i+1 < len(text) && text[i+1] == b {
			buf.WriteByte(b)
			i += 2
			continue
		}
		if b == '}' {
			return nil, fmt.Errorf("byte %d: unexpected }", i+1)
		}
		k, _, ok := strings.Cut(text[i+1:], "}")
		if !ok {
			return nil, fmt.Errorf("byte %d: missing }", i+1)
		}
		part := fragment{literal: buf.String()}
		if strings.HasPrefix(k, "@") {
			op, err := parseCommand(k, &open)
			if err != nil {
				return nil, fmt.Errorf("byte %d: %w", i+1, err)
			}
			part.command = op
		} else {
			if _, ok := params[k]; !ok {
				return nil, fmt.Errorf("byte %d: undeclared parameter %q", i+1, k)
			}
			used[k] = true
			part.param = k
		}
		out = append(out, part)
		buf.Reset()
		if len(out) > 512 {
			return nil, fmt.Errorf("more than 512 substitutions")
		}
		i += len(k) + 2
	}
	if open {
		return nil, fmt.Errorf("unclosed emphasis")
	}
	if buf.Len() > 0 {
		out = append(out, fragment{literal: buf.String()})
	}
	for k, p := range params {
		if !p.Optional && !used[k] {
			return nil, fmt.Errorf("byte %d: missing {%s}", len(text)+1, k)
		}
	}
	return out, nil
}

// Pseudo affects literals only. Expansion is a percentage above normal width.
type Pseudo struct {
	Expansion int
	RTL       bool
}

var accent = strings.NewReplacer("a", "á", "e", "ë", "i", "í", "o", "ö", "u", "ü", "A", "Å", "E", "É", "c", "ç")

func pseudo(literal string, expansion int) string {
	var b strings.Builder
	var tag bool
	bonus := 0
	for _, c := range literal {
		if c == '<' {
			tag = true
		}
		if tag || c <= ' ' {
			b.WriteRune(c)
		} else {
			a := accent.Replace(string(c))
			b.WriteString(a)
			bonus += expansion
			if bonus >= 100 {
				b.WriteString(a)
				bonus -= 100
			}
		}
		if c == '>' {
			tag = false
		}
	}
	return b.String()
}

func (p Pattern) Format(lang string, args Args, profile Pseudo) (string, error) {
	return p.Present(lang, args, profile, nil, nil)
}

// Present collects directions from compiled literals only. Parameter and glyph text never enter the parser.
func (p Pattern) Present(lang string, args Args, profile Pseudo, glyph func(string) string, commands *[]Command) (string, error) {
	var out strings.Builder
	if profile.Expansion < 0 || profile.Expansion > 100 {
		return "", fmt.Errorf("expansion out of range")
	}
	expanded := profile.Expansion > 0 || profile.RTL
	if !expanded && len(p) == 1 && p[0].param == "" && p[0].command.Kind == "" && len(p[0].literal) <= 4*maxText {
		return p[0].literal, nil
	}
	if expanded && len(p) > 0 {
		out.WriteRune('[')
	}
	var counted, runes int
	for _, part := range p {
		s := part.literal
		if expanded {
			s = pseudo(s, profile.Expansion)
		}
		out.WriteString(s)
		if c := part.command; c.Kind != "" {
			switch c.Kind {
			case "br":
				out.WriteByte('\n')
			case "glyph":
				var hint string
				if glyph != nil {
					hint = glyph(c.Action)
				}
				if hint == "" {
					hint = "[" + c.Action + "]"
				}
				if len(hint) > 512 || !utf8.ValidString(hint) {
					return "", fmt.Errorf("invalid action hint")
				}
				out.WriteString(hint)
			default:
				if commands != nil {
					runes += utf8.RuneCountInString(out.String()[counted:])
					counted = out.Len()
					c.At = runes
					*commands = append(*commands, c)
				}
			}
		}
		if part.param != "" {
			val, ok := args[part.param]
			if !ok {
				return "", fmt.Errorf("missing {%s}", part.param)
			}
			value := val.display(lang)
			if val.Type == String && value != "" && (RTL(lang) || profile.RTL || strings.ContainsFunc(value, func(r rune) bool { return r >= 0x590 && r <= 0x8ff })) {
				out.WriteRune('\u2068')
				for _, r := range value {
					if (r < 0x2066 || r > 0x2069) && (r < 0x202a || r > 0x202e) {
						out.WriteRune(r)
					}
				}
				out.WriteRune('\u2069')
			} else {
				out.WriteString(value)
			}
		}
		if out.Len() > 4*maxText {
			return "", fmt.Errorf("formatted text exceeds limit")
		}
	}
	if expanded && len(p) > 0 {
		out.WriteRune(']')
	}
	return out.String(), nil
}

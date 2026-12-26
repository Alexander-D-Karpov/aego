package captions

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/mediatime"
)

// Format selects the UTF-8 interchange profile. No input is interpreted as HTML.
type Format string

const (
	WebVTT Format = "vtt"
	SubRip Format = "srt"
)

// Exchange is a preview. Present Losses before saving and keep IDs alongside numbered SRT cues.
type Exchange struct {
	Data   []byte
	IDs    []string
	Losses []string
}

var milliseconds = mediatime.Rate{Num: 1000, Den: 1}
var entities = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func (t *Track) Export(f Format) (Exchange, error) {
	var result Exchange
	var out strings.Builder
	if f == WebVTT {
		out.WriteString("WEBVTT\n\n")
	} else if f != SubRip {
		return result, fmt.Errorf("unknown subtitle format %q", f)
	}
	for i, c := range t.cues {
		start, _ := milliseconds.Nearest(c.Start)
		end, _ := milliseconds.Nearest(c.End)
		if start >= end || end > int64((1<<63-1)/mediatime.Millisecond) {
			return Exchange{}, fmt.Errorf("cue %q cannot be represented in milliseconds", c.ID)
		}
		if err := validPayload(c.Text); err != nil {
			return Exchange{}, fmt.Errorf("cue %q: %w", c.ID, err)
		}
		text := c.Text
		loss := make([]string, 0, 8)
		if c.Style != "" {
			loss = append(loss, "style")
		}
		if c.Region != "" {
			loss = append(loss, "region")
		}
		if c.Sound {
			loss = append(loss, "sound category")
		}
		if c.Key != "" {
			loss = append(loss, "translation key")
		}
		if c.Clip != "" {
			loss = append(loss, "clip")
		}
		if c.Priority != 0 {
			loss = append(loss, "priority")
		}
		if c.Start%mediatime.Millisecond != 0 || c.End%mediatime.Millisecond != 0 {
			loss = append(loss, "submillisecond timing")
		}
		if f == WebVTT {
			if !identifier(c.ID) {
				return Exchange{}, fmt.Errorf("unsupported WebVTT ID %q", c.ID)
			}
			out.WriteString(c.ID)
			text = entities.Replace(text)
			if c.Speaker != "" {
				if strings.TrimSpace(c.Speaker) != c.Speaker {
					return Exchange{}, fmt.Errorf("invalid voice in %q", c.ID)
				}
				text = "<v " + entities.Replace(c.Speaker) + ">" + text + "</v>"
			}
		} else {
			if c.Speaker != "" {
				loss = append(loss, "speaker")
			}
			if strings.ContainsAny(text, "<>") {
				return Exchange{}, fmt.Errorf("cue %q: angle brackets not supported in plain SRT", c.ID)
			}
			out.WriteString(strconv.Itoa(i + 1))
			result.IDs = append(result.IDs, c.ID)
		}
		if len(loss) != 0 {
			result.Losses = append(result.Losses, c.ID+": "+strings.Join(loss, ", "))
		}
		fmt.Fprintf(&out, "\n%s --> %s\n%s\n\n", timestamp(start, f), timestamp(end, f), text)
		if out.Len() > MaxBytes {
			return Exchange{}, fmt.Errorf("export exceeds %d bytes", MaxBytes)
		}
	}
	result.Data = []byte(out.String())
	return result, nil
}

func validPayload(s string) error {
	if strings.TrimSpace(s) == "" || !plain(s, MaxText, true) {
		return fmt.Errorf("empty or invalid subtitle text")
	}
	for line := range strings.SplitSeq(s, "\n") {
		if strings.TrimSpace(line) == "" {
			return fmt.Errorf("empty subtitle line")
		}
	}
	return nil
}

func timestamp(ms int64, f Format) string {
	dot := '.'
	if f == SubRip {
		dot = ','
	}
	return fmt.Sprintf("%02d:%02d:%02d%c%03d", ms/3600000, ms/60000%60, ms/1000%60, dot, ms%1000)
}

func decimal(s string, limit int64) (int64, bool) {
	if len(s) == 0 || len(s) > 15 {
		return 0, false
	}
	n := int64(0)
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int64(s[i]-'0')
		if n > limit {
			return 0, false
		}
	}
	return n, true
}

func parseTime(s string, f Format) (mediatime.Tick, error) {
	fail := func() (mediatime.Tick, error) { return 0, fmt.Errorf("invalid %s timestamp %.48q", f, s) }
	dot := "."
	if f == SubRip {
		dot = ","
	}
	unit, frac, ok := strings.Cut(s, dot)
	if !ok || len(frac) != 3 {
		return fail()
	}
	ms, ok := decimal(frac, 999)
	if !ok {
		return fail()
	}
	hh, rest, ok := strings.Cut(unit, ":")
	if !ok {
		return fail()
	}
	mm, ss, ok := strings.Cut(rest, ":")
	if !ok && f == WebVTT {
		mm, ss, hh = hh, rest, "00"
	}
	if len(hh) < 2 || len(mm) != 2 || len(ss) != 2 {
		return fail()
	}
	h, a := decimal(hh, int64((1<<63-1)/mediatime.Second/3600))
	m, b := decimal(mm, 59)
	sec, c := decimal(ss, 59)
	if !a || !b || !c {
		return fail()
	}
	return milliseconds.At(((h*60+m)*60+sec)*1000 + ms)
}

func identifier(s string) bool {
	return s != "" && plain(s, 128, false) && strings.TrimSpace(s) == s && !strings.Contains(s, "-->") && s != "NOTE" && !strings.HasPrefix(s, "NOTE ") && s != "STYLE" && s != "REGION"
}

// Import accepts plain WebVTT (optional voice) or numbered plain SRT. An SRT map must cover every number.
func Import(data []byte, f Format, ids []string) (*Track, error) {
	if len(data) > MaxBytes || !utf8.Valid(data) || len(ids) > MaxCues {
		return nil, fmt.Errorf("invalid subtitle encoding or size")
	}
	if f != WebVTT && f != SubRip || f == WebVTT && len(ids) > 0 {
		return nil, fmt.Errorf("invalid subtitle format or ID mapping")
	}
	raw := strings.TrimPrefix(string(data), "\ufeff")
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	if f == WebVTT {
		rest, ok := strings.CutPrefix(raw, "WEBVTT\n")
		if !ok || (rest != "" && !strings.HasPrefix(rest, "\n")) {
			return nil, fmt.Errorf("expected WEBVTT and a blank line")
		}
		raw = rest
	}
	var cues []Cue
	for {
		raw = strings.TrimLeft(raw, "\n")
		if raw == "" {
			break
		}
		if len(cues) >= MaxCues {
			return nil, fmt.Errorf("more than %d cues", MaxCues)
		}
		block, rest, _ := strings.Cut(raw, "\n\n")
		raw = rest
		n := len(cues) + 1
		c, err := parseBlock(strings.TrimSuffix(block, "\n"), n, f, ids)
		if err != nil {
			return nil, fmt.Errorf("cue %d: %w", n, err)
		}
		if n > 1 && cues[n-2].Start > c.Start {
			return nil, fmt.Errorf("cue %d: starts out of order", n)
		}
		cues = append(cues, c)
	}
	if len(ids) > 0 && len(ids) != len(cues) {
		return nil, fmt.Errorf("SRT mapping has %d entries for %d cues", len(ids), len(cues))
	}
	return Prepare(cues)
}

func parseBlock(block string, n int, f Format, ids []string) (Cue, error) {
	var c Cue
	first, rest, ok := strings.Cut(block, "\n")
	if !ok {
		return c, fmt.Errorf("missing timing or text")
	}
	c.ID = "cue-" + strconv.Itoa(n)
	timing, text := first, rest
	if f == SubRip {
		if first != strconv.Itoa(n) {
			return c, fmt.Errorf("expected consecutive SRT number %d", n)
		}
		if n <= len(ids) {
			c.ID = ids[n-1]
		}
		timing, text, _ = strings.Cut(rest, "\n")
	} else if !strings.Contains(first, "-->") {
		if !identifier(first) {
			return c, fmt.Errorf("unsupported WebVTT block or identifier")
		}
		c.ID = first
		timing, text, _ = strings.Cut(rest, "\n")
	}
	if len(timing) > 100 {
		return c, fmt.Errorf("timing line too long")
	}
	fields := strings.Fields(timing)
	if len(fields) != 3 || fields[1] != "-->" {
		return c, fmt.Errorf("expected two timestamps with no settings")
	}
	var err error
	if c.Start, err = parseTime(fields[0], f); err != nil {
		return c, err
	}
	if c.End, err = parseTime(fields[2], f); err != nil {
		return c, err
	}
	if f == WebVTT {
		if strings.HasPrefix(text, "<v ") {
			voice, line, found := strings.Cut(text[3:], ">")
			if !found || strings.TrimSpace(voice) == "" || strings.TrimSpace(voice) != voice {
				return c, fmt.Errorf("invalid voice")
			}
			if c.Speaker, err = decode(voice); err != nil {
				return c, err
			}
			text = strings.TrimSuffix(line, "</v>")
		}
		if text, err = decode(text); err != nil {
			return c, err
		}
	} else if strings.ContainsAny(text, "<>") {
		return c, fmt.Errorf("SRT tags are not supported")
	}
	if err = validPayload(text); err != nil {
		return c, err
	}
	c.Text = text
	return c, nil
}

// Only decode the six WebVTT named escapes. Never rescan decoded text as markup.
func decode(s string) (string, error) {
	if strings.ContainsAny(s, "<>") {
		return "", fmt.Errorf("unsupported WebVTT markup")
	}
	var out strings.Builder
	for {
		a, b, ok := strings.Cut(s, "&")
		out.WriteString(a)
		if !ok {
			break
		}
		entity, rest, found := strings.Cut(b, ";")
		if !found {
			return "", fmt.Errorf("unterminated WebVTT escape")
		}
		switch entity {
		case "amp":
			out.WriteByte('&')
		case "lt":
			out.WriteByte('<')
		case "gt":
			out.WriteByte('>')
		case "lrm":
			out.WriteRune('\u200e')
		case "rlm":
			out.WriteRune('\u200f')
		case "nbsp":
			out.WriteRune('\u00a0')
		default:
			return "", fmt.Errorf("unsupported WebVTT escape")
		}
		s = rest
	}
	return out.String(), nil
}

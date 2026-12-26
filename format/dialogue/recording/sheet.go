// Package recording exchanges localized recording sheets without changing a graph or a translation table.
package recording

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
)

const (
	MaxBytes = 4 << 20
	MaxRows  = 16384
)

// Row identifies one performance independently of the translated text or the graph's filename.
type Row struct {
	Graph, Scene, LineID, Key                string
	Locale, Take, File, Role, Emotion, Notes string
	Text, State, Status                      string
	Source, Revision                         uint32
	Active                                   bool
}

func field(n *aetext.Node, key string) string {
	v, _ := n.Field(key)
	return v.Str
}

func Sheet(graph ids.AssetID, scene string, root *aetext.Node, g *dialogue.Graph, table *locales.Prepared) ([]Row, error) {
	if graph.IsZero() || root == nil || g == nil || table == nil {
		return nil, fmt.Errorf("recording sheet requires a graph and translations")
	}
	var rows []Row
	size := 0
	for _, n := range root.Blocks {
		if n.Head != "line" {
			continue
		}
		id, _ := n.Attr("id")
		key := field(n, "text")
		index, known := table.Keys[key]
		takes := g.Takes(id.Str)
		for _, lang := range table.Languages {
			r := Row{Graph: graph.String(), Scene: scene, LineID: id.Str, Key: key, Locale: lang.Tag, Role: field(n, "speaker"), Emotion: field(n, "emotion"), Notes: field(n, "note"), State: "missing"}
			if r.Emotion == "" {
				r.Emotion = "neutral"
			}
			if known {
				e := &table.Entries[index]
				t := e.Translations[lang.Tag]
				r.Revision = t.Revision
				r.Source = e.Translations[table.Default].Revision
				r.Text = t.Forms[locales.Other]
				if p, ok := table.Patterns[r.Text]; ok {
					if formatted, err := p.Format(lang.Tag, nil, locales.Pseudo{}); err == nil {
						r.Text = formatted
					}
				}
				if r.Text != "" {
					r.State = t.State
					if e.Stale(lang.Tag, table.Default) {
						r.State = "stale"
					}
				}
			}
			add := func(name string, active bool, status string) error {
				r.Take, r.Active, r.Status = name, active, status
				r.File = r.LineID + "." + r.Locale + "." + name + ".wav"
				size += len(r.Text) + len(r.Scene) + len(r.Notes) + len(r.File) + len(r.Key) + len(r.Role) + len(r.Emotion) + len(name) + len(r.LineID) + len(r.Locale) + 64
				if size > MaxBytes || len(rows) >= MaxRows {
					return fmt.Errorf("recording sheet exceeds exchange budget")
				}
				rows = append(rows, r)
				return nil
			}
			found := false
			for _, take := range takes {
				if take.Language != lang.Tag {
					continue
				}
				found = true
				status := "recorded"
				if take.Revision != r.Revision || r.State != locales.Ready {
					status = "review"
				}
				if err := add(take.ID, take.Active, status); err != nil {
					return nil, err
				}
			}
			if !found {
				if err := add("radio", true, "missing"); err != nil {
					return nil, err
				}
			}
		}
	}
	return rows, nil
}

var columns = []string{"Graph", "Scene", "LineID", "Key", "Locale", "Take", "File", "Role", "Emotion", "Notes", "Text", "State", "Status", "Source", "Revision", "Active"}

// Protect text cells when a recording sheet is opened in spreadsheet software.
func cell(s string) string {
	if s != "" && strings.ContainsRune("'=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

func Encode(rows []Row, ext string) ([]byte, error) {
	if len(rows) > MaxRows {
		return nil, fmt.Errorf("too many recording rows")
	}
	var b bytes.Buffer
	switch ext {
	case ".csv":
		w := csv.NewWriter(&b)
		if err := w.Write(columns); err != nil {
			return nil, err
		}
		for _, r := range rows {
			fields := []string{r.Graph, r.Scene, r.LineID, r.Key, r.Locale, r.Take, r.File, r.Role, r.Emotion, r.Notes, r.Text, r.State, r.Status,
				strconv.FormatUint(uint64(r.Source), 10), strconv.FormatUint(uint64(r.Revision), 10), strconv.FormatBool(r.Active)}
			for i := range fields {
				fields[i] = cell(fields[i])
			}
			if err := w.Write(fields); err != nil {
				return nil, err
			}
			if b.Len() > MaxBytes {
				return nil, fmt.Errorf("recording sheet too large")
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return nil, err
		}
	case ".json":
		b.WriteByte('[')
		for i, r := range rows {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := json.NewEncoder(&b).Encode(r); err != nil {
				return nil, err
			}
			if b.Len() > MaxBytes {
				return nil, fmt.Errorf("recording sheet too large")
			}
		}
		b.WriteByte(']')
	default:
		return nil, fmt.Errorf("choose CSV or JSON")
	}
	if b.Len() > MaxBytes {
		return nil, fmt.Errorf("recording sheet too large")
	}
	return b.Bytes(), nil
}

func Decode(data []byte, ext string) ([]Row, error) {
	if len(data) > MaxBytes || !utf8.Valid(data) {
		return nil, fmt.Errorf("invalid UTF-8 or oversized recording sheet")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var rows []Row
	switch ext {
	case ".json":
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if tok, err := d.Token(); err != nil || tok != json.Delim('[') {
			return nil, fmt.Errorf("expected a recording list")
		}
		for d.More() {
			if len(rows) >= MaxRows {
				return nil, fmt.Errorf("too many recording rows")
			}
			var r Row
			if err := d.Decode(&r); err != nil {
				return nil, err
			}
			rows = append(rows, r)
		}
		if tok, err := d.Token(); err != nil || tok != json.Delim(']') || d.Decode(new(any)) != io.EOF {
			return nil, fmt.Errorf("invalid end of recording list")
		}
	case ".csv":
		d := csv.NewReader(bytes.NewReader(data))
		d.FieldsPerRecord = len(columns)
		if head, err := d.Read(); err != nil || !slices.Equal(head, columns) {
			return nil, fmt.Errorf("unexpected recording columns")
		}
		for {
			f, err := d.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if len(rows) >= MaxRows {
				return nil, fmt.Errorf("too many recording rows")
			}
			for i, s := range f {
				if strings.HasPrefix(s, "'") && cell(s[1:]) == s {
					f[i] = s[1:]
				}
			}
			source, e1 := strconv.ParseUint(f[13], 10, 32)
			rev, e2 := strconv.ParseUint(f[14], 10, 32)
			active, e3 := strconv.ParseBool(f[15])
			if e1 != nil || e2 != nil || e3 != nil {
				return nil, fmt.Errorf("invalid revision or active flag on recording row %d", len(rows)+2)
			}
			rows = append(rows, Row{f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[8], f[9], f[10], f[11], f[12], uint32(source), uint32(rev), active})
		}
	default:
		return nil, fmt.Errorf("choose CSV or JSON")
	}
	for i, r := range rows {
		if r.Graph == "" || r.LineID == "" || r.Key == "" || r.Locale == "" || r.Take == "" || r.File == "" || path.Base(r.File) != r.File || strings.ContainsAny(r.File, ":\\\x00") || !slices.Contains([]string{".wav", ".ogg"}, strings.ToLower(path.Ext(r.File))) {
			return nil, fmt.Errorf("invalid recording identity or filename at row %d", i+1)
		}
	}
	return rows, nil
}

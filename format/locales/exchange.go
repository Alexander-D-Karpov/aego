package locales

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Change struct{ Key, Locale, Action string }
type Plan struct {
	Changes                             []Change
	Added, Replaced, Skipped, Conflicts int
	next                                *Table
	before                              []byte
}

func (p *Plan) Apply(current *Table) (*Table, error) {
	if p == nil || p.Conflicts != 0 || p.next == nil {
		return nil, fmt.Errorf("resolve import conflicts first")
	}
	b, err := current.Write()
	if err != nil || !bytes.Equal(b, p.before) {
		return nil, fmt.Errorf("translation table changed after preview")
	}
	return p.next.Clone(), nil
}

func sortedEntries(t *Table) []Entry {
	entries := slices.Clone(t.Entries)
	slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.Key(), b.Key()) })
	return entries
}

func (t *Table) Export(format, language string) ([]byte, error) {
	var b bytes.Buffer
	var err error
	switch format {
	case "json":
		return t.Write()
	case "csv":
		err = t.writeCSV(&b)
	case "po":
		err = t.writePO(&b, language)
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
	if err != nil {
		return nil, err
	}
	if b.Len() > MaxSource {
		return nil, fmt.Errorf("exchange file exceeds %d bytes", MaxSource)
	}
	return b.Bytes(), nil
}

// Import constructs an isolated merge. Baseline is the version last saved by the editor.
func (t *Table) Import(format string, data []byte, baseline *Table) (*Plan, error) {
	if !utf8.Valid(data) || len(data) > MaxSource {
		return nil, fmt.Errorf("invalid UTF-8 or exchange file too large")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	plan := &Plan{next: t.Clone()}
	var err error
	if plan.before, err = t.Write(); err != nil {
		return nil, err
	}
	var incoming []Entry
	switch format {
	case "json":
		p, err := Parse(data)
		if err != nil {
			return nil, err
		}
		if p.Default != t.Default {
			return nil, fmt.Errorf("different source locale %s", p.Default)
		}
		incoming = p.Entries
		for _, l := range p.Languages {
			plan.next.enable(l)
		}
	case "csv":
		incoming, err = readCSV(data)
	case "po":
		incoming, err = t.readPO(data)
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
	if err != nil {
		return nil, err
	}
	byID := map[string]int{}
	for i, e := range plan.next.Entries {
		byID[e.ID] = i
	}
	saved := map[string]Entry{}
	if baseline != nil {
		for _, e := range baseline.Entries {
			saved[e.ID] = e
		}
	}
	for _, e := range incoming {
		i, exists := byID[e.ID]
		if !exists {
			i = len(plan.next.Entries)
			byID[e.ID] = i
			n := e
			n.Translations = map[string]Translation{}
			plan.next.Entries = append(plan.next.Entries, n)
		}
		dest := &plan.next.Entries[i]
		if !sameDefinition(e, *dest) {
			return nil, fmt.Errorf("%s: identity, key or signature changed; rename explicitly", e.Key())
		}
		for _, lang := range slices.Sorted(maps.Keys(e.Translations)) {
			plan.next.enable(Language{Tag: lang})
			next := e.Translations[lang]
			old, found := dest.Translations[lang]
			change := Change{Key: e.Key(), Locale: lang}
			original := saved[e.ID].Translations[lang]
			switch {
			case found && next.State == old.State && maps.Equal(next.Forms, old.Forms) && next.Revision <= old.Revision && (lang == t.Default || next.Source == old.Source):
				next = old
				plan.Skipped++
				change.Action = "skip"
			case baseline != nil && !reflect.DeepEqual(old, original) || found && (next.Revision < old.Revision || next.Source < old.Source):
				plan.Conflicts++
				change.Action = "conflict"
			case !found:
				plan.Added++
				change.Action = "add"
			default:
				if next.Revision == old.Revision {
					next.Revision++
					if lang == t.Default {
						next.Source = next.Revision
					}
				}
				plan.Replaced++
				change.Action = "replace"
			}
			plan.Changes = append(plan.Changes, change)
			dest.Translations[lang] = next
		}
	}
	if _, err = Prepare(plan.next); err != nil {
		return nil, err
	}
	if _, err = plan.next.Write(); err != nil {
		return nil, err
	}
	return plan, nil
}

func (t *Table) enable(l Language) {
	if !slices.ContainsFunc(t.Languages, func(other Language) bool { return other.Tag == l.Tag }) {
		t.Languages = append(t.Languages, l)
	}
}
func sameDefinition(a, b Entry) bool {
	return a.Key() == b.Key() && a.ID == b.ID && slices.Equal(a.Params, b.Params) && a.Count == b.Count
}

var columns = []string{"key", "domain", "context", "locale", "form", "text", "note", "state", "id", "parameters", "count", "sourceRevision", "revision", "aliases"}

func (t *Table) writeCSV(out io.Writer) error {
	w := csv.NewWriter(out)
	if err := w.Write(columns); err != nil {
		return err
	}
	for _, e := range sortedEntries(t) {
		params, _ := json.Marshal(e.Params)
		aliases, _ := json.Marshal(e.Aliases)
		for _, l := range slices.Sorted(maps.Keys(e.Translations)) {
			tr := e.Translations[l]
			for _, k := range slices.Sorted(maps.Keys(tr.Forms)) {
				row := []string{e.Name, e.Domain, e.Context, l, k, tr.Forms[k], e.Note, tr.State, e.ID, string(params), e.Count, fmt.Sprint(tr.Source), fmt.Sprint(tr.Revision), string(aliases)}
				if err := w.Write(row); err != nil {
					return err
				}
			}
		}
	}
	w.Flush()
	return w.Error()
}

// encoding/csv normalizes CRLF even inside quoted fields. Protect literal CR first.
func readCSV(data []byte) ([]Entry, error) {
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("NUL in CSV")
	}
	src := bytes.Clone(data)
	quoted := false
	for i, b := range src {
		if b == '"' {
			quoted = !quoted
		}
		if quoted && b == '\r' {
			src[i] = 0
		}
	}
	r := csv.NewReader(bytes.NewReader(src))
	header, err := r.Read()
	if err != nil || !slices.Equal(header, columns) {
		return nil, fmt.Errorf("expected CSV header %v", columns)
	}
	ids := map[string]int{}
	var entries []Entry
	for n := 2; ; n++ {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		for i, s := range row {
			row[i] = strings.ReplaceAll(s, "\x00", "\r")
		}
		tag, err := Canonical(row[3])
		if err != nil {
			return nil, fmt.Errorf("CSV row %d: %w", n, err)
		}
		e := Entry{Name: row[0], Domain: row[1], Context: row[2], Note: row[6], ID: row[8], Count: row[10]}
		source, err1 := strconv.ParseUint(row[11], 10, 32)
		rev, err2 := strconv.ParseUint(row[12], 10, 32)
		if err1 != nil || err2 != nil || json.Unmarshal([]byte(row[9]), &e.Params) != nil || json.Unmarshal([]byte(row[13]), &e.Aliases) != nil {
			return nil, fmt.Errorf("CSV row %d: bad revision, parameters or aliases", n)
		}
		i, found := ids[e.ID]
		if !found {
			i = len(entries)
			ids[e.ID] = i
			e.Translations = map[string]Translation{}
			entries = append(entries, e)
		} else if !sameDefinition(entries[i], e) || entries[i].Note != e.Note {
			return nil, fmt.Errorf("CSV row %d: inconsistent definition", n)
		}
		tr, exists := entries[i].Translations[tag]
		if !exists {
			tr = Translation{Forms: map[string]string{}, State: row[7], Source: uint32(source), Revision: uint32(rev)}
		} else if tr.State != row[7] || tr.Source != uint32(source) || tr.Revision != uint32(rev) {
			return nil, fmt.Errorf("CSV row %d: inconsistent translation", n)
		}
		if _, dup := tr.Forms[row[4]]; dup {
			return nil, fmt.Errorf("CSV row %d: duplicate %s/%s/%s", n, e.Key(), tag, row[4])
		}
		tr.Forms[row[4]] = row[5]
		entries[i].Translations[tag] = tr
	}
	return entries, nil
}

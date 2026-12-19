package locales

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

type pluralMap struct {
	formula string
	forms   []string
}

func gettext(lang string) (pluralMap, error) {
	switch Base(lang) {
	case "en", "de", "es", "it", "nl", "sv", "fi":
		return pluralMap{"nplurals=2; plural=(n != 1);", []string{"one", Other}}, nil
	case "ru", "uk":
		return pluralMap{"nplurals=3; plural=(n%10==1 && n%100!=11 ? 0 : n%10>=2 && n%10<=4 && (n%100<12 || n%100>14) ? 1 : 2);", []string{"one", "few", "many"}}, nil
	case "ar":
		return pluralMap{"nplurals=6; plural=(n==0 ? 0 : n==1 ? 1 : n==2 ? 2 : n%100>=3 && n%100<=10 ? 3 : n%100>=11 && n%100<=99 ? 4 : 5);", []string{"zero", "one", "two", "few", "many", Other}}, nil
	case "ja", "zh", "ko":
		return pluralMap{"nplurals=1; plural=0;", []string{Other}}, nil
	}
	return pluralMap{}, fmt.Errorf("%s has no supported PO plural mapping", lang)
}

// Metadata keeps source identity, omitted categories and forms without a gettext integer index.
type poInfo struct {
	ID               string
	State            string
	Source, Revision uint32
	Omitted          []string          `json:",omitempty"`
	Additional       map[string]string `json:",omitempty"`
}

func (t *Table) writePO(b *bytes.Buffer, tag string) error {
	rule, err := gettext(tag)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(t.Languages, func(l Language) bool { return l.Tag == tag }) {
		return fmt.Errorf("unknown PO locale %s", tag)
	}
	fmt.Fprintf(b, "msgid \"\"\nmsgstr \"\"\n%q\n%q\n%q\n", "Content-Type: text/plain; charset=UTF-8\n", "Language: "+tag+"\n", "Plural-Forms: "+rule.formula+"\n")
	for _, e := range sortedEntries(t) {
		src := e.Translations[t.Default]
		tr, ok := e.Translations[tag]
		if !ok {
			tr = Translation{Source: src.Revision, Revision: 1, State: Draft}
		}
		info := poInfo{ID: e.ID, State: tr.State, Source: tr.Source, Revision: tr.Revision, Additional: maps.Clone(tr.Forms)}
		forms := rule.forms
		if e.Count == "" {
			forms = []string{Other}
		}
		for _, f := range forms {
			if _, ok := tr.Forms[f]; !ok {
				info.Omitted = append(info.Omitted, f)
			}
			delete(info.Additional, f)
		}
		data, _ := json.Marshal(info)
		fmt.Fprintf(b, "\n#. AEGO %s\n", data)
		if e.Note != "" {
			fmt.Fprintf(b, "#. %q\n", e.Note)
		}
		if tr.State == Fuzzy {
			b.WriteString("#, fuzzy\n")
		}
		fmt.Fprintf(b, "msgctxt %q\n", e.Key())
		if e.Count == "" {
			fmt.Fprintf(b, "msgid %q\nmsgstr %q\n", src.Forms[Other], tr.Forms[Other])
		} else {
			singular, has := src.Forms["one"]
			if !has {
				singular = src.Forms[Other]
			}
			fmt.Fprintf(b, "msgid %q\nmsgid_plural %q\n", singular, src.Forms[Other])
			for i, form := range forms {
				fmt.Fprintf(b, "msgstr[%d] %q\n", i, tr.Forms[form])
			}
		}
		if b.Len() > MaxSource {
			return fmt.Errorf("PO size limit exceeded")
		}
	}
	return nil
}

type poEntry struct {
	fields map[string]string
	info   poInfo
	fuzzy  bool
	line   int
}

func poEntries(data []byte) ([]poEntry, error) {
	scan := bufio.NewScanner(bytes.NewReader(data))
	scan.Buffer(nil, MaxSource)
	var out []poEntry
	var rec poEntry
	last := ""
	finish := func() {
		if len(rec.fields) > 0 {
			out = append(out, rec)
		}
		rec = poEntry{}
		last = ""
	}
	for i := 1; scan.Scan(); i++ {
		line := strings.TrimSpace(scan.Text())
		if line == "" {
			finish()
			continue
		}
		if rec.fields == nil {
			rec.line = i
			rec.fields = map[string]string{}
		}
		if s, ok := strings.CutPrefix(line, "#. AEGO "); ok {
			if rec.info.ID != "" || json.Unmarshal([]byte(s), &rec.info) != nil {
				return nil, fmt.Errorf("PO line %d: invalid metadata", i)
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			if strings.HasPrefix(line, "#,") && strings.Contains(line, "fuzzy") {
				rec.fuzzy = true
			}
			continue
		}
		if !strings.HasPrefix(line, "\"") {
			cut := strings.IndexAny(line, " \t")
			if cut <= 0 {
				return nil, fmt.Errorf("PO line %d: missing quoted string", i)
			}
			last = line[:cut]
			line = strings.TrimSpace(line[cut:])
			if _, dup := rec.fields[last]; dup {
				return nil, fmt.Errorf("PO line %d: repeated %s", i, last)
			}
		}
		value, err := strconv.Unquote(line)
		if err != nil || !strings.HasPrefix(line, "\"") || last == "" || len(rec.fields[last])+len(value) > maxText {
			return nil, fmt.Errorf("PO line %d: invalid string or size", i)
		}
		rec.fields[last] += value
	}
	finish()
	return out, scan.Err()
}
func (t *Table) readPO(data []byte) ([]Entry, error) {
	records, err := poEntries(data)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 || records[0].fields["msgid"] != "" || len(records[0].fields) != 2 {
		return nil, fmt.Errorf("PO line 1: expected header")
	}
	var language, formula string
	for _, line := range strings.Split(records[0].fields["msgstr"], "\n") {
		k, v, _ := strings.Cut(line, ":")
		switch k {
		case "Language":
			if language != "" {
				return nil, fmt.Errorf("duplicate PO Language")
			}
			language = strings.TrimSpace(v)
		case "Plural-Forms":
			if formula != "" {
				return nil, fmt.Errorf("duplicate PO formula")
			}
			formula = strings.TrimSpace(v)
		}
	}
	lang, err := Canonical(language)
	if err != nil {
		return nil, err
	}
	rule, err := gettext(lang)
	if err != nil {
		return nil, err
	}
	normalize := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if normalize(rule.formula) != normalize(formula) {
		return nil, fmt.Errorf("PO line 1 %s: unsupported Plural-Forms", lang)
	}
	existing := map[string]Entry{}
	for _, e := range t.Entries {
		existing[e.Key()] = e
	}
	var result []Entry
	for _, r := range records[1:] {
		fields := r.fields
		key := fields["msgctxt"]
		e, ok := existing[key]
		if !ok || r.info.ID != "" && r.info.ID != e.ID {
			return nil, fmt.Errorf("PO line %d: unknown, renamed or repeated key %s", r.line, key)
		}
		delete(existing, key)
		src := e.Translations[t.Default]
		id, has := fields["msgid"]
		singular, one := src.Forms["one"]
		if !one || e.Count == "" {
			singular = src.Forms[Other]
		}
		if !has || id != singular || e.Count != "" && fields["msgid_plural"] != src.Forms[Other] {
			return nil, fmt.Errorf("PO line %d %s: source text changed", r.line, key)
		}
		tr := Translation{Source: r.info.Source, Revision: r.info.Revision, State: r.info.State, Forms: map[string]string{}}
		if r.info.ID == "" {
			tr.Source = src.Revision
			tr.Revision = max(1, e.Translations[lang].Revision)
			tr.State = Ready
		}
		if r.fuzzy {
			tr.State = Fuzzy
		}
		delete(fields, "msgctxt")
		delete(fields, "msgid")
		forms := rule.forms
		if e.Count == "" {
			forms = []string{Other}
		} else {
			delete(fields, "msgid_plural")
		}
		for f, text := range r.info.Additional {
			if slices.Contains(forms, f) {
				return nil, fmt.Errorf("PO line %d: repeated %s", r.line, f)
			}
			tr.Forms[f] = text
		}
		for i, f := range forms {
			field := "msgstr"
			if e.Count != "" {
				field = fmt.Sprintf("msgstr[%d]", i)
			}
			s, found := fields[field]
			if !found {
				return nil, fmt.Errorf("PO line %d: missing %s", r.line, field)
			}
			delete(fields, field)
			if s == "" && slices.Contains(r.info.Omitted, f) {
				continue
			}
			tr.Forms[f] = s
		}
		if len(fields) > 0 {
			return nil, fmt.Errorf("PO line %d: unexpected fields", r.line)
		}
		if len(tr.Forms) == 0 {
			continue
		}
		e.Translations = map[string]Translation{lang: tr}
		result = append(result, e)
	}
	return result, nil
}

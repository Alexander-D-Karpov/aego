package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/captions"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
)

func titlePath(rel string, format captions.Format) bool {
	return fs.ValidPath(rel) && !strings.HasPrefix(rel, ".") && !strings.Contains(rel, "/.") &&
		!strings.ContainsAny(rel, ":\\") && path.Ext(rel) == "."+string(format)
}

func readTitleFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > captions.MaxBytes {
		return nil, fmt.Errorf("invalid subtitle exchange file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, captions.MaxBytes+1))
	if len(b) > captions.MaxBytes {
		return nil, fmt.Errorf("subtitle file grew during read")
	}
	return b, err
}

func writeTitleFile(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(name)
	}
	return err
}

func exportTitles(dir, name string, f captions.Format, ex captions.Exchange) error {
	if !titlePath(name, f) {
		return fmt.Errorf("invalid subtitle path %q", name)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if f != captions.SubRip {
		return writeTitleFile(root, name, ex.Data)
	}
	side := name + ".ids.json"
	ids, err := json.Marshal(ex.IDs)
	if err != nil {
		return err
	}
	if err = writeTitleFile(root, side, ids); err != nil {
		return err
	}
	if err = writeTitleFile(root, name, ex.Data); err != nil {
		_ = root.Remove(side)
	}
	return err
}

func importTitles(dir, name string, f captions.Format) (*captions.Track, error) {
	if !titlePath(name, f) {
		return nil, fmt.Errorf("invalid subtitle path %q", name)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := readTitleFile(root, name)
	if err != nil {
		return nil, err
	}
	var ids []string
	if f == captions.SubRip {
		side, e := readTitleFile(root, name+".ids.json")
		if e == nil {
			if err = json.Unmarshal(side, &ids); err != nil || len(ids) == 0 || len(ids) > captions.MaxCues {
				return nil, errors.New("invalid SRT ID mapping")
			}
		} else if !errors.Is(e, fs.ErrNotExist) {
			return nil, e
		}
	}
	return captions.Import(data, f, ids)
}

func titleText(table *locales.Prepared, lang, key string) (string, error) {
	i, ok := table.Keys[key]
	if !ok {
		return "", fmt.Errorf("missing translation key %q", key)
	}
	t := table.Entries[i].Translations[lang].Forms[locales.Other]
	if t == "" {
		return "", fmt.Errorf("missing translation %s / %s", key, lang)
	}
	if pattern, ok := table.Patterns[t]; ok {
		return pattern.Format(lang, nil, locales.Pseudo{})
	}
	return t, nil
}

// Resolve IDs first. Only a unique exact translation can match a new external cue.
func matchText(table *locales.Prepared, lang, text, current string) (string, error) {
	if current != "" {
		if t, err := titleText(table, lang, current); err == nil && t == text {
			return current, nil
		}
	}
	var found string
	for i := range table.Entries {
		entry := &table.Entries[i]
		if t, err := titleText(table, lang, entry.Key()); err != nil || t != text {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("more than one %s translation matches %.70q", lang, text)
		}
		found = entry.Key()
	}
	if found == "" {
		return "", fmt.Errorf("add %.70q to the %s translation catalog first", text, lang)
	}
	return found, nil
}

func relinkTitles(tr, current *captions.Track, table *locales.Prepared, lang string) (*captions.Track, error) {
	items := tr.Cues()
	if len(items) == 0 || len(items) > dialogue.MaxLineCues {
		return nil, fmt.Errorf("unexpected number of captions for one line")
	}
	for i, external := range items {
		c, known := current.Find(external.ID)
		if !known {
			c.ID = external.ID
		}
		c.Start, c.End = external.Start, external.End
		var err error
		c.Key, err = matchText(table, lang, external.Text, c.Key)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, err)
		}
		if external.Speaker != "" {
			c.Speaker, err = matchText(table, lang, external.Speaker, c.Speaker)
			if err != nil {
				return nil, err
			}
		}
		items[i] = c
	}
	return captions.Prepare(items)
}

func localizedExport(tr *captions.Track, table *locales.Prepared, lang string, f captions.Format) (captions.Exchange, error) {
	cues := tr.Cues()
	if len(cues) == 0 {
		return captions.Exchange{}, errors.New("no cues to export")
	}
	for i := range cues {
		c := &cues[i]
		var err error
		c.Text, err = titleText(table, lang, c.Key)
		if err != nil {
			return captions.Exchange{}, err
		}
		if c.Speaker != "" {
			c.Speaker, err = titleText(table, lang, c.Speaker)
			if err != nil {
				return captions.Exchange{}, err
			}
		}
	}
	lines, err := captions.Prepare(cues)
	if err != nil {
		return captions.Exchange{}, err
	}
	return lines.Export(f)
}

func (v *graphView) titleExchange(f captions.Format, lang string, writing bool) {
	table := v.lines.table
	if table == nil {
		v.editErr = errors.New(i18n.Tr("editor.dialogue.no_catalog", "Create a translation catalog in Assets first."))
		return
	}
	docs, rev, line, track := v.ed.Docs, v.rev, v.titles.line, v.titleTrack()
	current := func() bool {
		if v.ed.Docs != docs || !v.doc.Binding.PreviewCurrent(rev) || line != v.titles.line || docs.InPlay() {
			return false
		}
		v.readLanguages()
		return v.lines.table == table
	}
	var ex captions.Exchange
	var message string
	name := line + "-" + lang + "." + string(f)
	if writing {
		var err error
		ex, err = localizedExport(track, table, lang, f)
		if err != nil {
			v.editErr = err
			return
		}
		if len(ex.Losses) > 0 {
			message = i18n.Tr("editor.dialogue.loss", "Only cue timing and text travel reliably. Review omitted or rounded fields.") + "\n" + strings.Join(ex.Losses[:min(3, len(ex.Losses))], "\n")
		}
	}
	title := i18n.Tr("editor.dialogue.import_titles", "Import subtitles")
	if writing {
		title = i18n.Tr("editor.dialogue.export_titles", "Export subtitles")
	}
	v.ed.Ask(context.Question{Title: title, Message: message, Buttons: applyButtons(), Fields: []string{i18n.Tr("editor.gameui.exchange_path", "File in project")}, Values: []string{name}, Submit: func(input []string) {
		if len(input) != 1 || !current() {
			return
		}
		path := strings.TrimSpace(input[0])
		if writing {
			v.editErr = exportTitles(docs.Abs("."), path, f, ex)
			if v.editErr == nil {
				v.ed.Notify(context.LevelInfo, path)
			}
			return
		}
		tr, err := importTitles(docs.Abs("."), path, f)
		if err == nil {
			tr, err = relinkTitles(tr, track, table, lang)
		}
		if err != nil {
			v.editErr = err
			return
		}
		msg := i18n.Tr("editor.dialogue.replace_titles", "Replace all cues on this line? Existing IDs keep their style and region.")
		msg += fmt.Sprintf("\n%d → %d", len(track.Cues()), len(tr.Cues()))
		v.ed.Ask(context.Question{Title: title, Message: msg, SafeChoice: true, Buttons: applyButtons(), Then: func(i int) {
			if i != 0 || !current() {
				return
			}
			v.editErr = v.writeTitles(rev, tr, nil)
			if v.editErr == nil {
				v.titles.selected = tr.Cues()[0].ID
				v.titles.group = nil
			}
		}})
	}})
}

package settings

import (
	"strings"
	"sync"

	"go.akarpov.ru/aego/engine/i18n"
)

// Catalog keys of the settings texts (D348): setting.<id>, setting.<id>.doc, setting.<id>.<choice>, setting.category.<name>.

type descKeys struct {
	title, doc, en string
	choices        map[string]string
}

var (
	keyMu      sync.RWMutex
	descKeyMap = map[string]*descKeys{}
	catKeyMap  = map[string]string{}
)

func keysOf(d *Desc) *descKeys {
	keyMu.RLock()
	k := descKeyMap[d.ID]
	keyMu.RUnlock()
	if k != nil {
		return k
	}
	k = &descKeys{title: "setting." + d.ID, doc: "setting." + d.ID + ".doc", en: d.Label(), choices: map[string]string{}}
	keyMu.Lock()
	descKeyMap[d.ID] = k
	keyMu.Unlock()
	return k
}

// Text is the setting's title in the current language.
func (d *Desc) Text() string { return d.TextIn("") }
func (d *Desc) TextIn(lang string) string {
	k := keysOf(d)
	return (i18n.Text{Key: k.title, En: k.en}).In(lang)
}

func (d *Desc) Matches(query, lang string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, terms := range [][]string{{d.ID, d.Label(), d.Doc, d.Category, d.TextIn(lang), d.HelpIn(lang), CategoryIn(d.Category, lang)}, d.Former, d.Keywords} {
		for _, v := range terms {
			if strings.Contains(strings.ToLower(v), q) {
				return true
			}
		}
	}
	return false
}
func (d *Desc) Help() string { return d.HelpIn("") }
func (d *Desc) HelpIn(lang string) string {
	if d.Doc == "" {
		return ""
	}
	return (i18n.Text{Key: keysOf(d).doc, En: d.Doc}).In(lang)
}

// ChoiceText is a choice's label in the current language; a choice without a label shows its name.
func (d *Desc) ChoiceText(c Choice) string { return d.ChoiceIn(c, "") }
func (d *Desc) ChoiceIn(c Choice, lang string) string {
	en := c.Label
	if en == "" {
		en = c.Name
	}
	if c.Name == "" {
		return en
	}
	k := keysOf(d)
	keyMu.RLock()
	key, ok := k.choices[c.Name]
	keyMu.RUnlock()
	if !ok {
		key = "setting." + d.ID + "." + c.Name
		keyMu.Lock()
		k.choices[c.Name] = key
		keyMu.Unlock()
	}
	return (i18n.Text{Key: key, En: en}).In(lang)
}

// CategoryText is a settings category in the current language.
func CategoryText(c string) string { return CategoryIn(c, "") }
func CategoryIn(c, lang string) string {
	keyMu.RLock()
	key, ok := catKeyMap[c]
	keyMu.RUnlock()
	if !ok {
		key = "setting.category." + c
		keyMu.Lock()
		catKeyMap[c] = key
		keyMu.Unlock()
	}
	return (i18n.Text{Key: key, En: c}).In(lang)
}

func (s *Store) RestartHint(k Key, lang string) string {
	v, pending := s.RestartValue(k)
	if !pending {
		return ""
	}
	return i18n.T("editor.projectsettings.pending_restart", "Current {active} · After restart {next}").In(lang,
		i18n.Str("active", s.Format(k)), i18n.Str("next", s.FormatValue(k, v)))
}

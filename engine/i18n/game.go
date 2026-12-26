package i18n

import (
	"fmt"
	"slices"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/locales"
)

const GameService = "i18n.game"

type ResourceCheck func(id ids.AssetID, kind string) bool

type GameCatalog struct {
	data   *locales.Prepared
	bundle *Bundle
}

func NewGameCatalog(table *locales.Prepared) *GameCatalog {
	b := NewBundle()
	for _, l := range table.Languages {
		c := &Catalog{Lang: l.Tag, Msgs: map[string]Message{}}
		for _, e := range table.Entries {
			tr, ok := e.Translations[l.Tag]
			if !ok || tr.State != locales.Ready || e.Stale(l.Tag, table.Default) {
				continue
			}
			msg := Message{Context: e.Context, Plural: map[Form]string{}}
			for k, s := range tr.Forms {
				msg.Plural[formOf(k)] = s
			}
			c.Msgs[e.ID] = msg
			c.Order = append(c.Order, e.ID)
		}
		_ = b.Add(c, "")
	}
	return &GameCatalog{table, b}
}

type Result struct {
	Text, Language, Category string
	Found                    bool
}

type Selection struct {
	owner    *Game
	ticket   uint64
	catalog  *GameCatalog
	chain    []string
	fonts    []ids.AssetID
	media    map[ids.AssetID]ids.AssetID
	pseudo   locales.Pseudo
	warnings []Problem
}

func (s *Selection) Language() string {
	if s == nil || len(s.chain) == 0 {
		return ""
	}
	return s.chain[0]
}

// LanguageAt reads the resolved fallback order without exposing mutable catalog storage.
func (s *Selection) LanguageAt(index int) string {
	if s == nil || uint(index) >= uint(len(s.chain)) {
		return ""
	}
	return s.chain[index]
}

func (s *Selection) RTL() bool { return s != nil && (s.pseudo.RTL || locales.RTL(s.Language())) }
func (s *Selection) Fonts() []ids.AssetID {
	if s == nil {
		return nil
	}
	return slices.Clone(s.fonts)
}
func (s *Selection) Media(base ids.AssetID) ids.AssetID {
	if s != nil {
		if id, ok := s.media[base]; ok {
			return id
		}
	}
	return base
}

func (c *GameCatalog) Select(pref string, platform []string, pseudo locales.Pseudo, check ResourceCheck) (*Selection, error) {
	if pseudo.Expansion < 0 || pseudo.Expansion > 100 {
		return nil, fmt.Errorf("invalid pseudo expansion %d", pseudo.Expansion)
	}
	chain, err := c.data.Graph.Chain(pref, platform)
	if err != nil {
		return nil, err
	}
	s := &Selection{catalog: c, chain: chain, pseudo: pseudo, media: map[ids.AssetID]ids.AssetID{}}
	for _, tag := range chain {
		for _, raw := range c.data.Graph.Fonts(tag) {
			id, _ := ids.ParseAssetID(raw)
			if slices.Contains(s.fonts, id) {
				continue
			}
			if check != nil && !check(id, "font") {
				return nil, fmt.Errorf("missing %s font %s", tag, id)
			}
			s.fonts = append(s.fonts, id)
		}
	}
	for _, m := range c.data.Media {
		base, _ := ids.ParseAssetID(m.Base)
		var selected ids.AssetID
		for i := 0; i <= len(chain); i++ {
			id := base
			if i < len(chain) {
				raw, ok := m.Variants[chain[i]]
				if !ok {
					continue
				}
				id, _ = ids.ParseAssetID(raw)
			}
			if check == nil || check(id, m.Kind) {
				selected = id
				break
			}
			if !m.Optional {
				return nil, fmt.Errorf("missing %s %s", m.Kind, id)
			}
			s.warnings = append(s.warnings, Problem{MissingKey, id.String(), "optional audio unavailable, using fallback or captions"})
		}
		s.media[base] = selected
	}
	return s, nil
}

// Game is confined to its world thread. Prepare a selection in isolation and publish only a current ticket.
type Game struct {
	*Selection
	revision, generation uint64
	reported             map[string]bool
	problems             []Problem
	onChange             func()
}

type Request struct {
	owner      *Game
	catalog    *GameCatalog
	generation uint64
	preference string
	platform   []string
	pseudo     locales.Pseudo
}

func (g *Game) Begin(c *GameCatalog, pref string, platform []string, pseudo locales.Pseudo) Request {
	g.generation++
	return Request{g, c, g.generation, pref, slices.Clone(platform), pseudo}
}
func (r Request) Prepare(check ResourceCheck) (*Selection, error) {
	if r.catalog == nil {
		return nil, fmt.Errorf("no catalog to prepare")
	}
	s, err := r.catalog.Select(r.preference, r.platform, r.pseudo, check)
	if err == nil {
		s.owner = r.owner
		s.ticket = r.generation
	}
	return s, err
}
func (g *Game) Publish(r Request, s *Selection) bool {
	if r.owner != g || r.generation != g.generation || s == nil || s.catalog != r.catalog || s.owner != g || s.ticket != r.generation {
		return false
	}
	g.generation++
	g.Selection = s
	g.revision++
	g.reported = map[string]bool{}
	g.problems = slices.Clone(s.warnings)
	if g.onChange != nil {
		g.onChange()
	}
	return true
}
func (g *Game) Revision() uint64 {
	if g == nil {
		return 0
	}
	return g.revision
}
func (g *Game) OnChange(fn func())  { g.onChange = fn }
func (g *Game) Problems() []Problem { return slices.Clone(g.problems) }
func (g *Game) Languages() []string {
	if g == nil || g.Selection == nil {
		return nil
	}
	result := make([]string, 0, len(g.catalog.data.Languages))
	for _, l := range g.catalog.data.Languages {
		result = append(result, l.Tag)
	}
	return result
}
func (g *Game) Change(pref string, platform []string, pseudo locales.Pseudo, check ResourceCheck) error {
	if g.Selection == nil {
		return fmt.Errorf("no game catalog")
	}
	r := g.Begin(g.catalog, pref, platform, pseudo)
	s, err := r.Prepare(check)
	if err != nil {
		return err
	}
	if !g.Publish(r, s) {
		return fmt.Errorf("stale language selection")
	}
	return nil
}

func (g *Game) Phrase(key string) (text, language string) {
	r := g.Translate(key, nil)
	return r.Text, r.Language
}

func (g *Game) Translate(key string, args locales.Args) Result {
	return g.translate(key, args, nil, nil)
}

// Present uses the same locale and plural fallback as Translate, returning a detached list of typing directions.
func (g *Game) Present(key string, args locales.Args, glyph func(string) string) (Result, []locales.Command) {
	var commands []locales.Command
	r := g.translate(key, args, glyph, &commands)
	if !r.Found {
		commands = nil
	}
	return r, commands
}

func (g *Game) translate(key string, args locales.Args, glyph func(string) string, commands *[]locales.Command) Result {
	failed := func(code, message string) Result {
		if g != nil && g.reported != nil && !g.reported[key] && len(g.reported) < 1024 {
			g.reported[key] = true
			g.problems = append(g.problems, Problem{code, key, message})
		}
		return Result{Text: "[" + key + "]"}
	}
	if g == nil || g.Selection == nil {
		return failed(MissingKey, "no project translations")
	}
	c := g.catalog
	i, ok := c.data.Keys[key]
	if !ok {
		return failed(MissingKey, "no such translation")
	}
	e := &c.data.Entries[i]
	if err := e.CheckArgs(args); err != nil {
		return failed(BadPlaceholder, err.Error())
	}
	for _, lang := range g.chain {
		m, ok := c.bundle.Catalog(lang).Msgs[e.ID]
		if !ok {
			continue
		}
		category := locales.Other
		if e.Count != "" {
			cat, err := locales.Cardinal(lang, args[e.Count])
			if err != nil {
				return failed(BadPlaceholder, err.Error())
			}
			category = cat
		}
		pattern, ok := m.Plural[formOf(category)]
		if !ok {
			pattern, ok = m.Plural[Other]
			category = locales.Other
		}
		if !ok {
			continue
		}
		if commands != nil {
			*commands = (*commands)[:0]
		}
		text, err := c.data.Patterns[pattern].Present(lang, args, g.pseudo, glyph, commands)
		if err == nil {
			return Result{text, lang, category, true}
		}
	}
	return failed(MissingKey, "no usable translation")
}

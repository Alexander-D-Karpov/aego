package gameui

import (
	"fmt"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/script/vm"
)

type translations struct {
	game        *i18n.Game
	faces       []ids.AssetID
	platform    []string
	preference  string
	pseudo      locales.Pseudo
	event       scriptevents.EventID
	pending     bool
	unsubscribe func()
}

func (h *Host) startTranslations(m *Module) error {
	h.assets = h.scene.Resolver()
	src, _ := h.assets.(asset.LocaleSource)
	p, err := asset.ProjectCatalog(src)
	if err != nil {
		return err
	}
	if p == nil {
		return nil
	}
	h.lang.platform = m.languages
	h.lang.event = m.languageEvent
	pref := locales.Auto
	var key settings.Key
	if h.settings != nil && m.languageKey != "" {
		key = h.settings.Key(m.languageKey)
		if key != 0 {
			pref = h.settings.Value(key).S
		}
	}
	if err = h.useCatalog(i18n.NewGameCatalog(p), pref, locales.Pseudo{}); err != nil {
		return err
	}
	h.world.SetView(i18n.GameService, h.lang.game)
	h.world.SetView(localization.ServiceID, localization.Media(h.lang.game))
	if key != 0 {
		h.lang.unsubscribe = h.settings.Subscribe(key, func(k settings.Key) {
			if err := h.SetLanguage(h.settings.Value(key).S); err != nil && h.log != nil {
				h.log.Error("Language change failed", log.F("reason", err.Error()))
			}
		})
	}
	return nil
}

func (h *Host) hasResource(id ids.AssetID, kind string) bool {
	if h.assets == nil {
		return false
	}
	if src, ok := h.assets.(asset.LocaleSource); ok && src.Index() != nil {
		dep, ok := src.Index().Lookup(id)
		if !ok || dep.Missing || dep.Error != "" || !asset.LocaleResourceKind(kind, dep.Kind) {
			return false
		}
	}
	switch kind {
	case "font":
		src, _ := h.assets.(fontSource)
		_, err := h.fonts.family(src, id, h.assets.Generation())
		return err == nil
	case "texture":
		// Headless worlds can verify prepared assets without a GPU.
		if src, ok := h.assets.(asset.LocaleSource); ok && h.fonts.device == nil {
			return src.Index() != nil
		}
		_, ok := h.assets.Texture(id)
		return ok
	case "video":
		src, ok := h.assets.(asset.VideoResolver)
		if !ok {
			return false
		}
		_, err := src.Video(id)
		return err == nil
	case "voice":
		_, ok := h.assets.(interface {
			Audio(ids.AssetID) ([]byte, bool)
		})
		return ok
	}
	return false
}

func (h *Host) useCatalog(c *i18n.GameCatalog, pref string, profile locales.Pseudo) error {
	g := h.lang.game
	if g == nil {
		g = &i18n.Game{}
	}
	ticket := g.Begin(c, pref, h.lang.platform, profile)
	next, err := ticket.Prepare(h.hasResource)
	if err != nil {
		return err
	}
	if !g.Publish(ticket, next) {
		return fmt.Errorf("language load superseded")
	}
	h.lang.game = g
	h.lang.pseudo = profile
	h.lang.preference = pref
	h.updateLanguage()
	return nil
}

// SetLanguage affects this world. Use the language setting to persist a project preference.
func (h *Host) SetLanguage(pref string) error {
	return h.changeLanguage(pref, h.lang.pseudo)
}

// PreviewLanguage expands literals and mirrors navigation without persisting a language setting.
func (h *Host) PreviewLanguage(expansion int, rtl bool) error {
	if expansion < 0 || expansion > 100 {
		return fmt.Errorf("expansion must be between 0 and 100 percent")
	}
	return h.changeLanguage(h.lang.preference, locales.Pseudo{Expansion: expansion, RTL: rtl})
}

func (h *Host) changeLanguage(pref string, profile locales.Pseudo) error {
	if h.lang.game == nil {
		return fmt.Errorf("project has no translation table")
	}
	if err := h.lang.game.Change(pref, h.lang.platform, profile, h.hasResource); err != nil {
		return err
	}
	h.lang.preference, h.lang.pseudo = pref, profile
	h.updateLanguage()
	h.lang.pending = true
	return nil
}

func (h *Host) updateLanguage() {
	h.StopSpeech()
	h.lang.faces = h.lang.game.Fonts()
	clear(h.tipRuns[:])
	clear(h.dragRuns[:])
	for _, key := range h.order {
		s, ok := h.arena.Get(key)
		if !ok {
			continue
		}
		h.localizeControls(s)
		s.layoutDirty = true
		for i := range s.state {
			s.state[i].textRun = textRun{}
			s.state[i].carets = nil
			clear(s.state[i].rows)
		}
		for i := range s.links {
			if s.links[i].spec.Source == "locale" {
				s.links[i].done = false
			}
		}
	}
}

func (h *Host) notifyLanguage() {
	if !h.lang.pending {
		return
	}
	h.lang.pending = false
	sink, ok := engine.ServiceOf[scriptevents.Sink](h.world, scriptevents.ServiceID)
	if !ok {
		return
	}
	b, ok := sink.(scriptevents.Broadcaster)
	in, stringsOK := sink.(scriptevents.Strings)
	if ok && stringsOK {
		b.Broadcast(h.lang.event, []vm.Value{in.Intern(h.Language())})
	}
}

func (h *Host) Language() string {
	if h == nil || h.lang.game == nil {
		return ""
	}
	return h.lang.game.Language()
}
func (h *Host) Translate(key string, args locales.Args) i18n.Result {
	return h.lang.game.Translate(key, args)
}
func (h *Host) Media(id ids.AssetID) ids.AssetID {
	if h.lang.game == nil {
		return id
	}
	return h.lang.game.Media(id)
}

func (h *Host) localizeControls(s *screen) {
	for i, p := range s.template.Items {
		read := func(key, text string) string {
			if key == "" || h.lang.game == nil {
				return text
			}
			if p.Domain != "" && !strings.Contains(key, ".") && len(key) != 32 {
				key = p.Domain + "." + key
			}
			result := h.Translate(key, nil)
			if !result.Found && text != "" {
				return text
			}
			return result.Text
		}
		w := &s.state[i]
		c := p.Element.Control
		w.accessible = read(c.NameKey, c.Name)
		w.placeholder = read(c.PlaceholderKey, c.Placeholder)
		w.tooltip = read(c.TooltipKey, c.Tooltip)
	}
}

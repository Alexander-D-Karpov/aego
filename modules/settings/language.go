package settings

import (
	"fmt"

	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	es "go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/format/locales"
)

func language(v schema.Value) error {
	if v.S == locales.Auto {
		return nil
	}
	tag, err := locales.Canonical(v.S)
	if err != nil {
		return err
	}
	if tag != v.S {
		return fmt.Errorf("use canonical language tag %s", tag)
	}
	return nil
}

// Version 1 used integer choices. A tag already written by a newer build takes precedence.
func migrateLanguage(n *aetext.Node, from, to int) error {
	tag := ""
	var old aetext.Value
	for _, f := range n.Fields {
		if f.Name != "language" {
			continue
		}
		if f.Value.Kind == aetext.VString {
			tag = f.Value.Str
		} else {
			old = f.Value
		}
	}
	if tag == "" {
		switch old.Kind {
		case aetext.VIdent:
			tag = old.Ident
		case aetext.VInt:
			if old.Int < 0 || old.Int > 2 {
				return fmt.Errorf("unknown legacy language %d", old.Int)
			}
			tag = []string{locales.Auto, "en", "ru"}[old.Int]
		default:
			return nil
		}
	}
	if tag != locales.Auto {
		canonical, err := locales.Canonical(tag)
		if err != nil {
			return err
		}
		tag = canonical
	}
	fields := n.Fields[:0]
	for _, f := range n.Fields {
		if f.Name != "language" {
			fields = append(fields, f)
		}
	}
	n.Fields = append(fields, aetext.Field{Name: "language", Value: aetext.String(tag)})
	return nil
}

func (m *Module) languageChoices(*es.Store) []es.Choice {
	tags := []string{"en", "ru"}
	for _, w := range m.worlds {
		if g, ok := engine.ServiceOf[*i18n.Game](w, i18n.GameService); ok {
			tags = g.Languages()
			break
		}
	}
	out := []es.Choice{{Name: locales.Auto, Label: "Automatic", Value: schema.String(locales.Auto)}}
	for _, tag := range tags {
		label := tag
		switch tag {
		case "en":
			label = "English"
		case "ru":
			label = "Русский"
		case "ar":
			label = "العربية"
		case "ja":
			label = "日本語"
		case "ko":
			label = "한국어"
		}
		out = append(out, es.Choice{Name: tag, Label: label, Value: schema.String(tag)})
	}
	return out
}

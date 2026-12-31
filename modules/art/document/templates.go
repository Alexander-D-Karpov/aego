package art

import (
	"crypto/rand"
	"encoding/hex"

	"go.akarpov.ru/aego/modules/art/document/internal/effects"
)

const EffectTemplateProperty = "aego.effectTemplate"

type EffectTemplate = effects.Template

func EffectTemplates() []EffectTemplate                 { return effects.List() }
func EffectTemplateOf(id string) (EffectTemplate, bool) { return effects.Lookup(id) }
func EffectTemplateBytes(id string) ([]byte, error)     { return effects.Read(id) }

// NewEffectDocument creates a separately editable drawing with a fresh identity and copy-on-write pixels.
func NewEffectDocument(id string, limits Limits) (*Document, error) {
	data, err := EffectTemplateBytes(id)
	if err != nil {
		return nil, err
	}
	doc, err := Decode(data, limits)
	if err != nil {
		return nil, err
	}
	var identity [16]byte
	if _, err = rand.Read(identity[:]); err != nil {
		doc.Close()
		return nil, err
	}
	doc.id = hex.EncodeToString(identity[:])
	return doc, nil
}

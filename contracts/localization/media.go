// Package localization exposes the current world's media lookup without owning resources.
package localization

import "go.akarpov.ru/aego/core/ids"

const ServiceID = "localization.media"
const PreferenceKind = "localization.preference"

// Lines exposes the selected locale chain and complete parameterless phrases to presenters.
type Lines interface {
	Language() string
	LanguageAt(int) string
	Phrase(key string) (text, language string)
}

type Media interface {
	Media(base ids.AssetID) ids.AssetID
}

package widgets

import "sync/atomic"

var translator atomic.Pointer[func(key, en string) string]

// SetTranslator publishes a catalog lookup for all widget hosts. A nil lookup restores English.
func SetTranslator(lookup func(key, en string) string) {
	translator.Store(&lookup)
}

func Tr(key, en string) string {
	if lookup := translator.Load(); lookup != nil && *lookup != nil {
		return (*lookup)(key, en)
	}
	return en
}

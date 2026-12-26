//go:build !aego_runtime

package docs_test

import (
	"testing"

	"go.akarpov.ru/aego/engine/docs"
)

func TestStoryHelpSearch(t *testing.T) {
	r, _ := build(t)
	guide, ok := r.Get("first-story")
	if !ok || guide.Translations["ru"].Body == "" || guide.Body == "" {
		t.Fatal("missing bilingual story tutorial")
	}
	for _, term := range []string{"Last Signal", "Последний сигнал"} {
		found := false
		for _, entry := range r.Search(term, 10) {
			found = found || entry.ID == guide.ID
		}
		if !found {
			t.Errorf("tutorial missing in search for %q", term)
		}
	}
	for _, code := range []string{"DLG001", "SEQ001", "VID001", "VID002", "AUD007", "AUD008", "AUD009"} {
		e, ok := r.Get(code)
		found := r.Search(code, 1)
		if !ok || e.Kind != docs.Code || e.Diag == nil || e.Body == "" || e.Translations["ru"].Body == "" || len(found) != 1 || found[0].ID != code {
			t.Errorf("%s is missing from F1, localized help or search", code)
		}
	}
}

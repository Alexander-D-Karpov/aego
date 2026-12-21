//go:build !aego_runtime

package docs_test

import (
	"testing"

	"aego/engine/docs"
)

func TestStoryHelpSearch(t *testing.T) {
	r, _ := build(t)
	for _, code := range []string{"DLG001", "SEQ001", "VID001", "VID002", "AUD007", "AUD008", "AUD009"} {
		e, ok := r.Get(code)
		found := r.Search(code, 1)
		if !ok || e.Kind != docs.Code || e.Diag == nil || e.Body == "" || e.Translations["ru"].Body == "" || len(found) != 1 || found[0].ID != code {
			t.Errorf("%s is missing from F1, localized help or search", code)
		}
	}
}

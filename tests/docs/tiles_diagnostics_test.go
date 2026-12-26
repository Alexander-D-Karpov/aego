//go:build !aego_runtime

package docs_test

import (
	"testing"

	"go.akarpov.ru/aego/engine/docs"
)

func TestTilesImplementedDiagnosticsHaveLocalizedPages(t *testing.T) {
	r, _ := build(t)
	for _, tc := range []struct {
		code, scope, severity string
	}{
		{"TIL002", docs.ScopeScene, "error"},
		{"TIL004", docs.ScopeAsset, "error"},
		{"TIL005", docs.ScopeAsset, "warning"},
		{"TIL006", docs.ScopeAsset, "warning"},
	} {
		e, ok := r.Get(tc.code)
		if !ok || e.Kind != docs.Code || e.Owner != "tiles" || e.Diag == nil {
			t.Errorf("%s diagnostic is missing from the Tiles registry", tc.code)
			continue
		}
		if e.Diag.Phase != tc.scope || e.Diag.Severity != tc.severity || e.Body == "" || e.Translations["ru"].Body == "" {
			t.Errorf("%s diagnostic is missing its scope, severity or bilingual explanation", tc.code)
		}
		if tc.scope == docs.ScopeScene && e.Diag.Example == "" {
			t.Errorf("%s is missing its diagnostic scene", tc.code)
		}
	}
}

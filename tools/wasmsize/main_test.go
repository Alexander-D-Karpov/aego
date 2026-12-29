package main

import "testing"

func TestPackageNames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		depth int
		want  string
	}{
		{"go.akarpov.ru_aego_engine_module.__Registry_.ProjectSection", 0, "aego_engine_module"},
		{"go.akarpov.ru_aego_modules_tiles.__Layer_.Set", 2, "aego_modules"},
		{"go.akarpov.ru/aego/modules/tiles.(*Layer).Set", 0, "go.akarpov.ru/aego/modules/tiles"},
		{"runtime.mallocgc", 2, "runtime"},
		{"type_go.akarpov.ru_aego_scene.Node", 2, "(types)"},
	} {
		if got := pkgOf(tc.name, tc.depth); got != tc.want {
			t.Errorf("pkgOf(%q, %d) = %q, want %q", tc.name, tc.depth, got, tc.want)
		}
	}
}

package main

import "testing"

func TestStandaloneDependencyAllowlist(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"bytes", true},
		{"example.com/library", true},
		{"go.akarpov.ru/aego/modules/art/document", true},
		{"go.akarpov.ru/aego/modules/art/document/internal/aseprite", true},
		{"go.akarpov.ru/aego/modules/art/document/internal/effects", true},
		{"go.akarpov.ru/aego/tools/artstudio/host", true},
		{"go.akarpov.ru/aego/tools/artstudio/wasm", true},
		{"go.akarpov.ru/aego/modules/art/document/internal", false},
		{"go.akarpov.ru/aego/modules/art/document/internal/other", false},
		{"go.akarpov.ru/aego/modules/art/document/internal/aseprite/other", false},
		{"go.akarpov.ru/aego/modules/art/document/other", false},
		{"go.akarpov.ru/aego/tools/artstudio/host/other", false},
		{"go.akarpov.ru/aego/engine", false},
		{"go.akarpov.ru/aego/editor", false},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			if got := standaloneDependencyAllowed(tc.path); got != tc.want {
				t.Fatalf("standaloneDependencyAllowed(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

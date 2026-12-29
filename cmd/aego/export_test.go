package main

import "testing"

func TestExportProfileConflicts(t *testing.T) {
	for _, pair := range [][]string{
		{"--release", "--development"},
		{"--single-package", "--split-levels", "--release"},
		{"--debug", "--release"},
		{"--debug", "--development"},
		{"--debug", "--release-json"},
		{"--development", "--release-json"},
		{"--mobile", "--release"},
		{"--server", "--debug"},
		{"--server", "--mobile", "--check"},
		{"--mobile"},
		{"--server", "--release-json"},
	} {
		if code := cmdExport(pair); code != 2 {
			t.Fatalf("%q: exit %d", pair, code)
		}
	}
}

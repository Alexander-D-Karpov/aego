//go:build !js

package integration

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestExternalSettingsClient(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mod := fmt.Sprintf("module example.org/relay\n\ngo 1.27\n\nrequire go.akarpov.ru/aego v0.0.0\nreplace go.akarpov.ru/aego => %s\n", strconv.Quote(filepath.ToSlash(root)))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0600); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("testdata/settingsclient/settings_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings_test.go"), src, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "test", "-v", "-count=1", "-mod=readonly", "-tags=aego_nonative", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	log, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("external module: %s: %v", log, err)
	}
	for _, action := range []string{"read", "cancel", "write", "stale"} {
		marker := "settings client sdk/" + action + " checked"
		if strings.Count(string(log), ": "+marker) != 1 {
			t.Fatalf("missing %s: %s", marker, log)
		}
		t.Log(marker)
	}
}

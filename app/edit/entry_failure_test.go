package edit

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/platform"
)

func TestUnattendedEditorFailure(t *testing.T) {
	const helper = "AEGO_TEST_UNATTENDED_FAILURE"
	if mode := os.Getenv(helper); mode != "" {
		platform.SetAlert(func(string, string) bool {
			os.Exit(42)
			return false
		})
		os.Args = []string{"aego-editor"}
		if mode == "shots" {
			t.Setenv(EnvShots, ".")
		} else {
			os.Args = append(os.Args, "-"+mode)
		}
		os.Args = append(os.Args, "aego://invalid")
		Main()
		return
	}
	for _, mode := range []string{"hidden", "headless", "shots"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			dir := t.TempDir()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUnattendedEditorFailure$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), helper+"="+mode, EnvShots+"=")
			for _, key := range []string{"HOME", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "APPDATA", "LOCALAPPDATA"} {
				cmd.Env = append(cmd.Env, key+"="+dir)
			}
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(output), "aego-editor: invalid example deep link") {
				t.Fatalf("expected noninteractive error and exit 1, got %v: %s", err, output)
			}
		})
	}
}

//go:build !js

package integration

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func readReplayRequest(t *testing.T) (string, int) {
	t.Helper()
	dir := os.Getenv("AEGO_REPLAY_TEST_DIR")
	if dir == "" {
		return "", 0
	}
	fps, err := strconv.Atoi(os.Getenv("AEGO_REPLAY_TEST_FPS"))
	if err != nil || fps != 30 && fps != 60 && fps != 144 {
		t.Fatal("invalid replay frame rate")
	}
	return dir, fps
}

func runReplayChild(t *testing.T, dir string, fps int, marker string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name, _, _ := strings.Cut(t.Name(), "/")
	cmd := exec.CommandContext(t.Context(), exe, "-test.v", "-test.run=^"+name+"$")
	cmd.Env = append(os.Environ(), "AEGO_REPLAY_TEST_DIR="+dir, "AEGO_REPLAY_TEST_FPS="+strconv.Itoa(fps))
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte(marker)) {
		t.Fatalf("%v %s", err, out)
	}
	t.Logf("%s", out)
}

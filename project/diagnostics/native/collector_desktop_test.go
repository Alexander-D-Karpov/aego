//go:build aego_export_smoke && (darwin || windows)

package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func buildChild(t *testing.T, dir, name, source string, args ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".c"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), args[0], args[1:]...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build private child: %v: %s", err, out)
	}
}

func checkNativeReport(t *testing.T, pid int, report, exe, debug, other, foreign string) {
	t.Helper()
	c := Detect()
	match, err := Verify(pid, report, exe, debug)
	if err != nil || match.Process != pid || match.Build == "" || match.Format != c.Format || !c.Verifier {
		t.Fatal(match, err)
	}
	t.Logf("verified %s %s process=%d build=%s", match.Format, match.Architecture, pid, match.Build)
	t.Log(c.System + " core supported checked")
	for _, bad := range []struct {
		pid        int
		exe, debug string
	}{
		{pid + 1, exe, debug}, {pid, other, debug}, {pid, exe, foreign}, {pid, exe, debug + ".missing"},
	} {
		if _, err := Verify(bad.pid, report, bad.exe, bad.debug); err == nil {
			t.Fatal("accepted unrelated process, executable or symbols")
		}
	}
	if _, err := Verify(pid, report+".missing", exe, debug); err == nil {
		t.Fatal("missing system report accepted")
	}
	t.Log(c.System + " core unavailable checked")
}

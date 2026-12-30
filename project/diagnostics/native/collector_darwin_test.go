//go:build aego_export_smoke && darwin

package native

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLocalCoreIdentity(t *testing.T) {
	c := Detect()
	if c.Provider != "DiagnosticReports" || c.Format != "ips" {
		t.Fatal(c)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("DiagnosticReports directory present before test=%t", c.Configured)
	var nonce [5]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	name := "ae" + hex.EncodeToString(nonce[:])
	dir := t.TempDir()
	path := func(n string) string { return filepath.Join(dir, n) }
	symbols := func(n string) string { return path(filepath.Join(n+".dSYM", "Contents", "Resources", "DWARF", n)) }
	for _, n := range []string{name, "other"} {
		buildChild(t, dir, n, "#include <stdlib.h>\nint main(void){abort();}\n", "cc", "-g", "-o", n, n+".c")
		cmd := exec.CommandContext(t.Context(), "dsymutil", path(n))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("dSYM: %v %s", err, out)
		}
	}
	cmd := exec.CommandContext(t.Context(), path(name))
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir}
	if err := cmd.Run(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGABRT {
		t.Fatal("expected controlled SIGABRT", err)
	}
	// Inspect only the new child's uniquely named report. Preserve the OS-owned original.
	roots := []string{filepath.Join(home, "Library", "Logs", c.Provider), filepath.Join(dir, "Library", "Logs", c.Provider), filepath.Join("/Library", "Logs", c.Provider)}
	var lastErr error
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		for _, root := range roots {
			entries, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if !(strings.HasPrefix(entry.Name(), name+"-") || strings.HasPrefix(entry.Name(), name+"_")) || !strings.HasSuffix(entry.Name(), ".ips") {
					continue
				}
				report := filepath.Join(root, entry.Name())
				if _, err := Verify(cmd.Process.Pid, report, path(name), symbols(name)); err != nil {
					lastErr = err
					continue
				}
				checkNativeReport(t, cmd.Process.Pid, report, path(name), symbols(name), path("other"), symbols("other"))
				return
			}
		}
	}
	if lastErr != nil {
		t.Fatal("macOS issued a report but identity verification failed:", lastErr)
	}
	t.Fatal("no .ips for the controlled child in user, child or system DiagnosticReports")
}

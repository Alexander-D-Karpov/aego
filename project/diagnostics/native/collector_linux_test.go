//go:build aego_export_smoke && linux && (amd64 || arm64)

package native

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

func TestLocalCoreIdentity(t *testing.T) {
	c := Detect()
	if c.System != "linux" || c.Format != "elf64" || !c.Verifier || c.Provider == "" {
		t.Fatal(c)
	}
	t.Logf("provider %s configured=%t, collecting only a private child with GDB", c.Provider, c.Configured)
	work := t.TempDir()
	run := func(tool string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), tool, args...)
		cmd.Dir = work
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + work, "LC_ALL=C", "DEBUGINFOD_URLS=", "TMPDIR=" + work}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", tool, err, out)
		}
		return out
	}
	file := func(name string) string { return filepath.Join(work, name) }
	const source = `#include <signal.h>
#include <stdio.h>
#include <unistd.h>
int main(void) {
    printf("test-pid=%d\n", (int)getpid());
    fflush(stdout);
    raise(SIGABRT);
    return 1;
}
`
	if err := os.WriteFile(file("child.c"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"child", "other"} {
		run("cc", "-g", fmt.Sprintf("-O%d", i), "-Wl,--build-id=sha1", "-o", name, "child.c")
		run("objcopy", "--only-keep-debug", name, name+".debug")
	}
	// Stop before signal delivery. The debugger writes only this process's memory to the temporary directory.
	out := run("gdb", "-nx", "-batch", "-iex", "set auto-load off", "-ex", "set disable-randomization off",
		"-ex", "handle SIGABRT stop nopass", "-ex", "run", "-ex", "generate-core-file child.core", "-ex", "kill", "./child")
	m := regexp.MustCompile(`test-pid=([0-9]+)`).FindSubmatch(out)
	if len(m) != 2 || !bytes.Contains(out, []byte("SIGABRT")) {
		t.Fatalf("missing child stop: %s", out)
	}
	pid, err := strconv.Atoi(string(m[1]))
	if err != nil || pid <= 0 {
		t.Fatal(err)
	}
	verify := func(id int, exe, symbols string) (Match, error) {
		return VerifyELF(id, file("child.core"), file(exe), file(symbols))
	}
	match, err := verify(pid, "child", "child.debug")
	if err != nil || match.Process != pid || match.Build == "" || match.Format != c.Format {
		t.Fatal(match, err)
	}
	t.Logf("verified %s %s process=%d build=%s", match.Format, match.Architecture, pid, match.Build)
	t.Log("linux core supported checked")
	for _, v := range []struct {
		pid        int
		exe, debug string
	}{
		{pid + 1, "child", "child.debug"}, {pid, "child", "other.debug"}, {pid, "other", "other.debug"},
	} {
		if _, err := verify(v.pid, v.exe, v.debug); !errors.Is(err, errIdentityMismatch) {
			t.Fatalf("mismatched %v: %v", v, err)
		}
	}
	if _, err := verify(pid, "child", "missing.debug"); err == nil {
		t.Fatal("missing debug symbols accepted")
	}
	if _, ok := linuxPolicy("|/missing/collector", func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }); ok {
		t.Fatal("missing collector reported available")
	}
	t.Log("linux core unavailable checked")
}

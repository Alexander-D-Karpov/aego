//go:build aego_update && aego_export_smoke

package update

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const oldRelease = "d836b002158c2c42e67cb468dbd0761e40d7735d"
const oldVersion = "0.15.1"
const nextVersion = "0.16.0-local"

func buildCommand(t *testing.T, dir, program string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), program, args...)
	cmd.Dir = dir
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", program, err, b)
	}
	return strings.TrimSpace(string(b))
}

func previousSource(t *testing.T, root string) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "release.zip")
	buildCommand(t, root, "git", "archive", "--format=zip", "--output="+file, oldRelease)
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	src := filepath.Join(dir, "src")
	if err := os.CopyFS(src, z); err != nil {
		t.Fatal(err)
	}
	native := filepath.Join(".cache", "native", runtime.GOOS+"_"+runtime.GOARCH)
	if err := os.CopyFS(filepath.Join(src, native), os.DirFS(filepath.Join(root, native))); err != nil {
		t.Fatal(err)
	}
	return src
}

func (k *kit) mustRun(exe string, env []string, want string, args ...string) {
	k.t.Helper()
	out, err := k.run(exe, env, args...)
	if err != nil || !strings.Contains(out, want) {
		k.t.Fatalf("%s %v: %v\n%s", exe, args, err, out)
	}
}

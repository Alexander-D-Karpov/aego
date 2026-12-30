//go:build aego_export_smoke

package fixture

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// DesktopGL keeps SDL and Windows GDI on the same Mesa driver for the lifetime of one test process.
func DesktopGL(t *testing.T, executable string) func() {
	t.Helper()
	if runtime.GOOS != "windows" {
		return func() {}
	}
	gl := os.Getenv("AEGO_TEST_OPENGL")
	if !filepath.IsAbs(gl) || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Fatal("expected the isolated Windows runner and MSYS2 Mesa")
	}
	var files []string
	remove := func() {
		for _, name := range files {
			if err := os.Remove(name); err != nil {
				t.Error(err)
			}
		}
		files = nil
	}
	t.Cleanup(remove)
	for _, dll := range []string{"opengl32.dll", "libgallium_wgl.dll"} {
		src, err := os.Open(filepath.Join(filepath.Dir(gl), dll))
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		path := filepath.Join(filepath.Dir(executable), dll)
		dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
		_, err = io.Copy(dst, src)
		if closeErr := dst.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return remove
}

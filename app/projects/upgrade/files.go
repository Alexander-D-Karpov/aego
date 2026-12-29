package upgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/vfs/osfs"
)

const maxFiles = 65536
const maxProject = 16 << 20
const maxTotal = 16 << 30

func source(name string, d fs.DirEntry) bool {
	top, _, _ := strings.Cut(name, "/")
	if slices.Contains([]string{".aego", ".git", "exports", "node_modules"}, top) {
		return false
	}
	base := strings.ToLower(d.Name())
	if base == ".env" || strings.HasPrefix(base, ".env.") || base == ".ssh" || base == ".git" || base == ".npmrc" || base == ".netrc" || strings.HasPrefix(base, ".aego-") {
		return false
	}
	if slices.Contains([]string{".key", ".pfx", ".p12", ".pem", ".aesave", ".aepak"}, filepath.Ext(base)) {
		return false
	}
	return top == project.FileName || slices.Contains(project.DefaultDirs, top) || slices.Contains([]string{"native", "tests", "locales", "translations", "addons", "README.md", "preview.png", "icon.png", "go.mod", "go.sum", ".gitignore"}, top)
}

func inventory(ctx context.Context, dir string) ([]File, []byte, error) {
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return nil, nil, errors.New("expected a project directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	for _, d := range []string{".aego", ".aego/cache", ".aego/source-transactions"} {
		info, err := root.Lstat(d)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() {
			return nil, nil, fmt.Errorf("invalid project directory %s", d)
		}
	}
	var raw bytes.Buffer
	var files []File
	var total int64
	names := map[string]bool{}
	buf := make([]byte, 128<<10)
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if !source(name, d) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		folded := strings.ToLower(name)
		if names[folded] || len(names) >= maxFiles || strings.ContainsAny(name, "\\:") || len(name) > 4096 || strings.Count(name, "/") > 128 {
			return fmt.Errorf("ambiguous or excessive project path %q", name)
		}
		names[folded] = true
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported project entry %s", name)
		}
		st, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Size() > maxTotal-total || name == project.FileName && st.Size() > maxProject {
			return fmt.Errorf("invalid or oversized project file %s", name)
		}
		total += st.Size()
		f := File{Path: name, Bytes: st.Size(), Mode: st.Mode().Perm()}
		dst := io.Discard
		if name == project.FileName {
			dst = &raw
		}
		f.SHA, err = copyFile(ctx, root, f, dst, buf)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if raw.Len() == 0 {
		return nil, nil, errors.New("missing or empty project.aego")
	}
	return files, raw.Bytes(), nil
}

func copyFile(ctx context.Context, r *os.Root, f File, dst io.Writer, buf []byte) (string, error) {
	st, err := r.Lstat(f.Path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != f.Bytes || st.Mode().Perm() != f.Mode {
		return "", fmt.Errorf("%s changed", f.Path)
	}
	file, err := r.Open(f.Path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	if f.Path == project.FileName {
		if err := osfs.LockShared(file); err != nil {
			return "", fmt.Errorf("settings file is locked: %w", err)
		}
		defer osfs.Unlock(file)
	}
	info, err := file.Stat()
	if err != nil || !os.SameFile(st, info) {
		return "", fmt.Errorf("%s changed during open", f.Path)
	}
	h := sha256.New()
	w := io.MultiWriter(h, dst)
	for left := f.Bytes; left > 0; {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		part := buf[:min(left, int64(len(buf)))]
		if _, err := io.ReadFull(file, part); err != nil {
			return "", err
		}
		if _, err := w.Write(part); err != nil {
			return "", err
		}
		left -= int64(len(part))
	}
	if n, err := file.Read(buf[:1]); n != 0 || err != io.EOF {
		return "", fmt.Errorf("%s changed during read", f.Path)
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if f.SHA != "" && digest != f.SHA {
		return "", fmt.Errorf("contents of %s changed", f.Path)
	}
	return digest, nil
}

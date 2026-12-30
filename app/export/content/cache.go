package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"

	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/vfs/osfs"
)

const pinFile = ".pinned"

type CacheEntry struct {
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	Pinned bool   `json:"pinned,omitempty"`
	Keep   string `json:"keep,omitempty"`
}

type CacheReport struct {
	Selection
	Bytes     int64        `json:"bytes"`
	Removable int64        `json:"removableBytes"`
	Entries   []CacheEntry `json:"entries"`
}

func cacheName(name string) bool {
	return validDigest(strings.TrimSuffix(strings.TrimSuffix(name, ".removing"), ".part"))
}

// Cache reports disk usage. Removal checks ownership again under the store lock.
func Cache(ctx context.Context, store string) (CacheReport, error) {
	r, release, err := lock(store, false)
	if err != nil {
		return CacheReport{}, err
	}
	defer release()
	s, err := selection(r)
	if err != nil {
		return CacheReport{}, err
	}
	result := CacheReport{Selection: s}
	dir, err := r.Open(".")
	if err != nil {
		return result, err
	}
	defer dir.Close()
	files, err := dir.ReadDir(256)
	if err != nil && err != io.EOF {
		return result, err
	}
	if len(files) >= 256 {
		return result, errors.New("too many items in content store")
	}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if !f.IsDir() {
			continue
		}
		child, err := r.OpenRoot(f.Name())
		if err != nil {
			return result, err
		}
		entry, err := inspectCacheEntry(child, s, f.Name())
		child.Close()
		if err != nil {
			return result, err
		}
		result.Bytes += entry.Bytes
		if entry.Keep == "" {
			result.Removable += entry.Bytes
		}
		result.Entries = append(result.Entries, entry)
	}
	slices.SortFunc(result.Entries, func(a, b CacheEntry) int { return strings.Compare(a.Name, b.Name) })
	return result, nil
}

func inspectCacheEntry(dir *os.Root, s Selection, name string) (CacheEntry, error) {
	entry := CacheEntry{Name: name}
	var err error
	entry.Bytes, err = dataBytes(dir, 1<<60, nil)
	if err != nil {
		return entry, err
	}
	_, err = dir.Lstat(pinFile)
	entry.Pinned = !os.IsNotExist(err)
	switch name {
	case s.Current:
		entry.Keep = "current"
	case s.Previous:
		entry.Keep = "previous"
	case s.Trial:
		entry.Keep = "trial"
	default:
		switch {
		case !cacheName(name):
			entry.Keep = "unknown"
		case (strings.HasSuffix(name, ".removing") || strings.HasSuffix(name, ".part")) && only(dir):
			return entry, nil
		case entry.Pinned:
			entry.Keep = "pinned"
		default:
			if _, err := ownedArchives(dir); err != nil {
				entry.Keep = "unknown"
				break
			}
			f, err := exclusiveManifest(dir)
			if err != nil {
				entry.Keep = "busy"
			} else {
				f.Close()
			}
		}
	}
	return entry, nil
}

func exclusiveManifest(dir *os.Root) (*os.File, error) {
	f, err := regular(dir, bundle.ManifestFile)
	if err != nil {
		return nil, err
	}
	if err = osfs.LockExclusive(f); err != nil {
		f.Close()
		return nil, errors.New("game packages are in use")
	}
	return f, nil
}

func ownedArchives(dir *os.Root) ([]string, error) {
	raw, err := read(dir, bundle.ManifestFile, bundle.MaxManifestBytes)
	if err != nil {
		return nil, err
	}
	d, err := readManifest(raw)
	if err != nil || len(d.Packages) == 0 {
		return nil, errors.New("missing game package list")
	}
	names := []string{bundle.ManifestFile}
	for _, pkg := range d.Packages {
		names = append(names, pkg.Archive)
	}
	if !only(dir, names...) {
		return nil, errors.New("unexpected files in content directory")
	}
	for _, name := range names {
		f, err := regular(dir, name)
		if os.IsNotExist(err) && name != bundle.ManifestFile {
			continue
		}
		if err != nil {
			return nil, err
		}
		single := osfs.SingleLink(f)
		f.Close()
		if !single {
			return nil, errors.New("unexpected hard link in content directory")
		}
	}
	return names[1:], nil
}

// Pin retains a complete revision even after it leaves the rollback history.
func Pin(ctx context.Context, store, revision string, keep bool) error {
	if !validDigest(revision) {
		return errors.New("expected an installed revision")
	}
	root, release, err := lock(store, false)
	if err != nil {
		return err
	}
	defer release()
	if _, err = checked(ctx, store, revision); err != nil {
		return err
	}
	dir, err := root.OpenRoot(revision)
	if err != nil {
		return err
	}
	defer dir.Close()
	st, err := dir.Lstat(pinFile)
	switch {
	case os.IsNotExist(err) && keep:
		f, err := dir.OpenFile(pinFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
	case os.IsNotExist(err):
		return nil
	case err != nil:
		return err
	case !st.Mode().IsRegular() || st.Size() != 0:
		return errors.New("unexpected pin marker")
	case keep:
		return nil
	default:
		if err := dir.Remove(pinFile); err != nil {
			return err
		}
	}
	return syncDir(dir)
}

// RemoveCached drops one explicitly named inactive installation or partial download.
func RemoveCached(ctx context.Context, store, name string) error {
	if !cacheName(name) {
		return errors.New("expected an exact cache entry name")
	}
	root, release, err := lock(store, false)
	if err != nil {
		return err
	}
	defer release()
	s, err := selection(root)
	if err != nil {
		return err
	}
	if st, err := root.Lstat(name); err != nil || !st.IsDir() {
		return errors.New("cache entry is not a directory")
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return err
	}
	if (strings.HasSuffix(name, ".removing") || strings.HasSuffix(name, ".part")) && only(dir) {
		dir.Close()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := root.Remove(name); err != nil {
			return err
		}
		return syncDir(root)
	}
	entry, err := inspectCacheEntry(dir, s, name)
	if err != nil || entry.Keep != "" {
		dir.Close()
		if err != nil {
			return err
		}
		return fmt.Errorf("cannot remove %s content", entry.Keep)
	}
	if validDigest(name) {
		if _, err := checked(ctx, store, name); err != nil {
			dir.Close()
			return err
		}
	}
	archives, err := ownedArchives(dir)
	if err != nil {
		dir.Close()
		return err
	}
	manifest, err := exclusiveManifest(dir)
	dir.Close()
	if err != nil {
		return err
	}
	identity, err := manifest.Stat()
	if err != nil {
		manifest.Close()
		return err
	}
	retired, err := retire(ctx, root, manifest, name)
	if err != nil {
		return err
	}
	name = retired
	dir, err = root.OpenRoot(name)
	if err != nil {
		return err
	}
	err = removeRetired(dir, identity, archives)
	dir.Close()
	if err != nil {
		return err
	}
	if err := root.Remove(name); err != nil {
		return err
	}
	return syncDir(root)
}

// Check for a new reader or a replacement before deleting any archives.
func removeRetired(dir *os.Root, identity os.FileInfo, archives []string) error {
	f, err := exclusiveManifest(dir)
	if err != nil {
		return err
	}
	current, err := f.Stat()
	if err != nil || !os.SameFile(identity, current) {
		f.Close()
		return errors.New("game packages changed during removal")
	}
	for _, file := range slices.Backward(archives) {
		if err := dir.Remove(file); err != nil && !os.IsNotExist(err) {
			f.Close()
			return err
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	return dir.Remove(bundle.ManifestFile)
}

// Windows cannot rename a directory containing an open manifest.
func retire(ctx context.Context, root *os.Root, manifest *os.File, name string) (string, error) {
	if runtime.GOOS == "windows" {
		if err := manifest.Close(); err != nil {
			return "", err
		}
	} else {
		defer manifest.Close()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.HasSuffix(name, ".removing") {
		return name, nil
	}
	dest := name + ".removing"
	if _, err := root.Lstat(dest); !os.IsNotExist(err) {
		return "", errors.New("finish the interrupted removal first")
	}
	if err := root.Rename(name, dest); err != nil {
		return "", err
	}
	return dest, syncDir(root)
}

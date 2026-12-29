// Package content plans and stages updates to exported game data in a separate local store.
package content

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/vfs/pakfs"
)

type Catalog struct {
	Format     int      `json:"format"`
	Revision   string   `json:"revision"`
	Generation string   `json:"generation"`
	Project    string   `json:"project"`
	AppID      string   `json:"appId,omitempty"`
	Target     string   `json:"target"`
	Engine     string   `json:"engine"`
	Version    string   `json:"version"`
	Bytes      int64    `json:"bytes"`
	Files      []Object `json:"files"`
	data       *bundle.Data
}

type Object struct {
	Path   string  `json:"path"`
	Size   int64   `json:"bytes"`
	Hash   string  `json:"sha256"`
	Blocks []Block `json:"blocks"`
}

type Block struct {
	Offset int64  `json:"offset"`
	Size   int64  `json:"bytes"`
	Hash   string `json:"sha256"`
}

func digest(raw []byte) string {
	s := sha256.Sum256(raw)
	return hex.EncodeToString(s[:])
}

func regular(r *os.Root, name string) (*os.File, error) {
	info, err := r.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file: " + name)
	}
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) {
		f.Close()
		return nil, errors.New("file changed while opening " + name)
	}
	return f, nil
}

func read(r *os.Root, name string, limit int64) ([]byte, error) {
	f, err := regular(r, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errors.New("file exceeds size limit: " + name)
	}
	return body, nil
}

func Inspect(ctx context.Context, dir string) (*Catalog, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	raw, err := read(r, bundle.ManifestFile, bundle.MaxManifestBytes)
	if err != nil {
		return nil, err
	}
	d, err := readManifest(raw)
	if err != nil {
		return nil, err
	}
	if len(d.Packages) == 0 {
		return nil, errors.New("content updates require a release built with --split-levels")
	}
	if main, ok := d.Index.Lookup(d.Game.MainScene); !ok || main.Kind != asset.ArtScene || len(main.Artifacts) == 0 {
		return nil, errors.New("missing startup scene")
	}
	manifest := Object{Path: bundle.ManifestFile, Size: int64(len(raw)), Hash: digest(raw)}
	manifest.Blocks = []Block{{0, manifest.Size, manifest.Hash}}
	c := &Catalog{Format: 1, Generation: d.Generation, Project: d.Game.Module, AppID: d.Game.AppID, Target: d.Target, Engine: d.Engine, Version: d.Game.Version, Bytes: manifest.Size, Files: []Object{manifest}, data: d}
	h := sha256.New()
	h.Write([]byte(manifest.Hash))
	buf := make([]byte, 128<<10)
	for _, p := range d.Packages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		obj, err := inspectArchive(ctx, r, p, buf)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.ID, err)
		}
		h.Write([]byte(obj.Hash))
		c.Bytes += obj.Size
		c.Files = append(c.Files, obj)
	}
	c.Revision = hex.EncodeToString(h.Sum(nil))
	return c, nil
}

// Verify uses the player mount to check ownership and every decoded artifact.
func Verify(ctx context.Context, dir string) (*Catalog, error) {
	c, err := Inspect(ctx, dir)
	if err != nil {
		return nil, err
	}
	d, fs, err := player.Mount(dir)
	if err != nil {
		return nil, err
	}
	defer fs.Unmount(bundle.Scheme)
	if d.Generation != c.Generation {
		return nil, errors.New("content changed during verification")
	}
	trace(ctx, Checkpoint{Step: CheckingFiles, Revision: c.Revision, Total: c.Bytes})
	for _, p := range d.Packages {
		for _, path := range p.Paths {
			f, err := fs.OpenContext(ctx, bundle.Scheme+"://"+path)
			if err != nil {
				return nil, err
			}
			if err = f.Close(); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

func inspectArchive(ctx context.Context, r *os.Root, p bundle.Package, buf []byte) (Object, error) {
	o := Object{Path: p.Archive, Size: p.Size}
	f, err := regular(r, p.Archive)
	if err != nil {
		return o, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return o, err
	}
	if st.Size() != p.Size {
		return o, errors.New("archive size mismatch")
	}
	a, err := pakfs.OpenCatalog(ctx, f, p.Size, p.Table, len(p.Paths))
	if err != nil {
		return o, err
	}
	if hex.EncodeToString(a.TableHash[:])+".aepak" != p.Archive {
		return o, errors.New("archive identity mismatch")
	}
	var offset int64
	fileHash := sha256.New()
	add := func(end int64) error {
		if end == offset {
			return nil
		}
		if end < offset || end > p.Size {
			return errors.New("unordered archive blocks")
		}
		h := sha256.New()
		if err := copyRange(ctx, io.MultiWriter(fileHash, h), f, offset, end-offset, buf); err != nil {
			return err
		}
		o.Blocks = append(o.Blocks, Block{offset, end - offset, hex.EncodeToString(h.Sum(nil))})
		offset = end
		return nil
	}
	for i, e := range a.Entries {
		if e.Path != p.Paths[i] {
			return o, errors.New("package path differs from catalog")
		}
		if err = add(int64(e.Offset)); err != nil {
			return o, err
		}
		if err = add(int64(e.Offset + e.CompressedSize)); err != nil {
			return o, err
		}
	}
	if err = add(p.Size); err != nil {
		return o, err
	}
	o.Hash = hex.EncodeToString(fileHash.Sum(nil))
	return o, nil
}

func copyRange(ctx context.Context, w io.Writer, r io.ReaderAt, off, size int64, buf []byte) error {
	for size > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(size, int64(len(buf)))
		chunk := buf[:n]
		if _, err := r.ReadAt(chunk, off); err != nil {
			return err
		}
		if _, err := w.Write(chunk); err != nil {
			return err
		}
		off += n
		size -= n
	}
	return ctx.Err()
}

type Plan struct {
	From         string   `json:"from,omitempty"`
	To           string   `json:"to"`
	Added        []string `json:"added,omitempty"`
	Changed      []string `json:"changed,omitempty"`
	Removed      []string `json:"removed,omitempty"`
	Reuse        int64    `json:"reusedBytes"`
	Transfer     int64    `json:"transferBytes"`
	Peak         int64    `json:"peakDataBytes"`
	ReusedBlocks int      `json:"reusedBlocks"`
}

type origin struct {
	name  string
	block Block
}

func sources(c *Catalog) map[string]origin {
	index := map[string]origin{}
	if c != nil {
		for _, f := range c.Files {
			for _, b := range f.Blocks {
				index[b.Hash] = origin{f.Path, b}
			}
		}
	}
	return index
}

func executable(e *asset.Entry) bool {
	for _, a := range e.Artifacts {
		if a.Kind == asset.ArtScript || a.Kind == asset.ArtShader {
			return true
		}
	}
	return false
}

func Compare(old, next *Catalog) (Plan, error) {
	if next == nil || next.data == nil || old != nil && old.data == nil {
		return Plan{}, errors.New("inspect the game data before comparison")
	}
	p := Plan{To: next.Revision, Peak: next.Bytes}
	if old != nil {
		if old.Project != next.Project || old.data.Game.ApplicationID() != next.data.Game.ApplicationID() || old.Target != next.Target || old.Engine != next.Engine || old.data.Game.MainScene != next.data.Game.MainScene {
			return Plan{}, errors.New("different project, target or engine")
		}
		p.From = old.Revision
		p.Peak += old.Bytes
		for _, e := range old.data.Index.Entries() {
			n, ok := next.data.Index.Lookup(e.ID)
			if !ok {
				if executable(e) {
					return Plan{}, errors.New("removing executable assets requires a game release")
				}
				p.Removed = append(p.Removed, e.ID.String())
			} else if e.Kind != n.Kind || !slices.Equal(e.Artifacts, n.Artifacts) || !slices.Equal(e.Deps, n.Deps) {
				if executable(e) || executable(n) {
					return Plan{}, errors.New("changing executable assets requires a game release")
				}
				p.Changed = append(p.Changed, e.ID.String())
			}
		}
	}
	for _, e := range next.data.Index.Entries() {
		if old != nil {
			if _, ok := old.data.Index.Lookup(e.ID); ok {
				continue
			}
			if executable(e) {
				return Plan{}, errors.New("adding executable assets requires a game release")
			}
		}
		p.Added = append(p.Added, e.ID.String())
	}
	src := sources(old)
	for _, f := range next.Files {
		for _, b := range f.Blocks {
			if o, ok := src[b.Hash]; ok && o.block.Size == b.Size {
				p.Reuse += b.Size
				p.ReusedBlocks++
			} else {
				p.Transfer += b.Size
			}
		}
	}
	slices.Sort(p.Added)
	slices.Sort(p.Changed)
	slices.Sort(p.Removed)
	return p, nil
}

const CatalogFile = "content.json"

// ReadCatalog loads the transfer plan without reading archive payloads. Verify the final bytes independently.
func ReadCatalog(dir string) (*Catalog, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	raw, err := read(r, CatalogFile, bundle.MaxManifestBytes)
	if err != nil {
		return nil, err
	}
	manifest, err := read(r, bundle.ManifestFile, bundle.MaxManifestBytes)
	if err != nil {
		return nil, err
	}
	return decodeCatalog(raw, manifest)
}

func decodeCatalog(raw, manifest []byte) (*Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	d, err := readManifest(manifest)
	if err != nil {
		return nil, err
	}
	if len(d.Packages) == 0 || c.Format != 1 || c.Generation != d.Generation || c.Project != d.Game.Module || c.AppID != d.Game.AppID || c.Engine != d.Engine || c.Target != d.Target || c.Version != d.Game.Version || len(c.Files) != len(d.Packages)+1 {
		return nil, errors.New("catalog does not match the manifest")
	}
	hash := sha256.New()
	var bytes int64
	for i, f := range c.Files {
		if i == 0 {
			if f.Path != bundle.ManifestFile || f.Size != int64(len(manifest)) || f.Hash != digest(manifest) || len(f.Blocks) != 1 || f.Blocks[0].Hash != f.Hash {
				return nil, errors.New("manifest size or digest mismatch")
			}
		} else {
			p := d.Packages[i-1]
			if f.Path != p.Archive || f.Size != p.Size || len(f.Blocks) > 2*len(p.Paths)+1 {
				return nil, errors.New("catalog file differs from package")
			}
		}
		var end int64
		for _, b := range f.Blocks {
			if b.Offset != end || b.Size <= 0 || b.Size > f.Size-end || !validDigest(b.Hash) {
				return nil, errors.New("invalid transfer range")
			}
			end += b.Size
		}
		if end != f.Size || !validDigest(f.Hash) {
			return nil, errors.New("incomplete transfer plan")
		}
		hash.Write([]byte(f.Hash))
		bytes += f.Size
	}
	if bytes != c.Bytes || hex.EncodeToString(hash.Sum(nil)) != c.Revision {
		return nil, errors.New("invalid content revision")
	}
	c.data = d
	return &c, nil
}

func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, err := hex.DecodeString(s)
	return err == nil && hex.EncodeToString(b) == s
}

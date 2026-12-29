package export

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/runtime/player"
	"go.akarpov.ru/aego/vfs/pakfs"
)

// Composition counts each physical entry once and retains every logical owner.
type Composition struct {
	Assets        []AssetRecord `json:"assets"`
	Version       int           `json:"version"`
	Plan          *bundle.Plan  `json:"-"`
	ManifestBytes int64         `json:"manifestBytes"`
	ArchiveBytes  int64         `json:"archiveBytes"`
	Overhead      int64         `json:"overheadBytes"`
	Payload       int64         `json:"payloadBytes"`
	Prepared      int64         `json:"preparedBytes"`
	Blocks        []Block       `json:"blocks"`
}
type Block struct {
	SHA256   string             `json:"sha256,omitempty"`
	Package  string             `json:"package,omitempty"`
	Path     string             `json:"path"`
	Kind     asset.ArtifactKind `json:"kind"`
	Hash     string             `json:"hash"`
	Encoding string             `json:"encoding"`
	Prepared int64              `json:"preparedBytes"`
	Physical int64              `json:"physicalBytes"`
	Startup  bool               `json:"startup"`
	Owners   []string           `json:"owners"`
}

func composition(idx *asset.Index, start ids.AssetID, packages []packedFile, manifest, total int64) (*Composition, error) {
	c := &Composition{Version: 1, Plan: bundle.ProjectPlan(idx, start), ManifestBytes: manifest}
	physical := map[string]pakfs.Entry{}
	groups := map[string]string{}
	for _, pak := range packages {
		c.ArchiveBytes += pak.web.Size
		for _, e := range pak.index.Entries {
			if _, exists := physical[e.Path]; exists {
				return nil, errors.New("duplicate physical block")
			}
			groups[e.Path] = pak.id
			physical[e.Path] = e
		}
	}
	byPath := map[string]*Block{}
	for _, e := range idx.Entries() {
		for _, a := range e.Artifacts {
			path, ok := strings.CutPrefix(a.Path, bundle.Scheme+"://")
			if !ok {
				return nil, fmt.Errorf("invalid export artifact %q", a.Path)
			}
			b := byPath[path]
			if b == nil {
				b = &Block{Path: path, Kind: a.Kind, Hash: a.Hash, Encoding: "stored", Prepared: a.Size, Physical: a.Size}
				if len(packages) > 0 {
					b.Package = groups[path]
					entry, ok := physical[path]
					if !ok || entry.Kind != a.Kind || int64(entry.UncompressedSize) != a.Size || hex.EncodeToString(entry.SHA256[:8]) != a.Hash {
						return nil, fmt.Errorf("packed entry differs from plan: %s", path)
					}
					b.Physical = int64(entry.CompressedSize)
					if entry.Codec == pakfs.CodecFlate {
						b.Encoding = "flate"
					}
					delete(physical, path)
				}
				c.Payload += b.Physical
				c.Prepared += b.Prepared
				byPath[path] = b
			}
			if b.Kind != a.Kind || b.Hash != a.Hash || b.Prepared != a.Size {
				return nil, fmt.Errorf("conflicting aliases for %s", path)
			}
			b.Owners = append(b.Owners, e.ID.String())
		}
	}
	for _, b := range byPath {
		slices.Sort(b.Owners)
		b.Owners = slices.Compact(b.Owners)
		c.Blocks = append(c.Blocks, *b)
	}
	slices.SortFunc(c.Blocks, func(a, b Block) int { return strings.Compare(a.Path, b.Path) })
	c.Overhead = total - c.Payload
	if len(physical) > 0 || c.Overhead < 0 || len(packages) == 0 && c.Overhead != 0 {
		return nil, errors.New("physical data size or inventory differs from plan")
	}
	return c, nil
}

// verifyOutput reopens the completed export through the player, without consulting source files.
func (j *job) verifyOutput() error {
	x, err := readExport(j.out)
	if err != nil {
		return err
	}
	if x.AppID != j.opt.Application.AppID || x.GameVersion != GameVersion(j.p) || x.Binary != j.rel(j.l.binary()) || x.Hash != j.rep.Hash || x.Profile != j.profile || x.Target != j.t.String() || x.StartScene != j.p.MainScene || x.DataSize != j.rep.DataSize {
		return errors.New("export identity differs from plan")
	}
	info, err := os.Lstat(j.l.binary())
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || x.BinarySize != info.Size() {
		return errors.New("runtime size differs from manifest")
	}
	d, fs, err := player.Mount(j.l.data)
	if err != nil {
		return err
	}
	defer fs.Unmount(bundle.Scheme)
	if d.Game.AppID != x.AppID || d.Game.Version != x.GameVersion || d.Game.MainScene != x.StartScene || d.Target != x.Target || d.Profile != x.Profile || d.Game.Module != x.Module {
		return errors.New("data manifest differs from export")
	}
	if _, ok := d.Index.Lookup(d.Game.MainScene); !ok {
		return errors.New("packaged startup scene is missing")
	}
	if j.rep.Layout == nil {
		return errors.New("missing physical export plan")
	}
	for i := range j.rep.Layout.Blocks {
		b := &j.rep.Layout.Blocks[i]
		if err := j.ctx().Err(); err != nil {
			return err
		}
		raw, err := fs.ReadFile(bundle.Scheme + "://" + b.Path)
		if err != nil {
			return err
		}
		h := sha256.Sum256(raw)
		b.SHA256 = hex.EncodeToString(h[:])
		if j.profile == bundle.Release && b.Kind == asset.ArtScript {
			if err := checkReleaseScript(raw); err != nil {
				return fmt.Errorf("release script %s: %w", b.Path, err)
			}
		}
		if int64(len(raw)) != b.Prepared || hex.EncodeToString(h[:8]) != b.Hash || filepath.Base(b.Path) != hex.EncodeToString(h[:12])+"."+string(b.Kind) {
			return fmt.Errorf("packaged content differs from plan: %s", b.Path)
		}
	}
	sum, err := buildSeal(j.ctx(), j.out, true)
	if err != nil {
		return err
	}
	if hex.EncodeToString(sum[:]) != x.Payload {
		return errors.New("export payload changed during verification")
	}
	j.rep.Payload = x.Payload
	return nil
}

package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

const (
	SetVersion       = 3
	MaxPackages      = 64
	MaxManifestBytes = 32 << 20
)

type Package struct {
	ID      string   `json:"id"`
	Archive string   `json:"archive"`
	Size    int64    `json:"bytes"`
	Table   int64    `json:"tableBytes"`
	Paths   []string `json:"paths"`
}

func (d *Data) PackageGeneration() string {
	h := sha256.New()
	for _, s := range []string{"aego-packages-3", d.Game.Module, d.Game.Version, d.Game.MainScene.String(), d.Engine, d.Target, d.Profile} {
		h.Write([]byte(strconv.Quote(s)))
	}
	if d.Game.AppID != "" {
		h.Write([]byte("/app/" + strconv.Quote(d.Game.AppID)))
	}
	for _, p := range d.Packages {
		h.Write([]byte(strconv.Quote(p.ID) + p.Archive + strconv.FormatInt(p.Size, 10) + "/" + strconv.FormatInt(p.Table, 10)))
		for _, path := range p.Paths {
			h.Write([]byte(strconv.Quote(path)))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func validID(s string) bool {
	if s == "core" || s == "shared" {
		return true
	}
	part, ok := strings.CutPrefix(s, "level:")
	if !ok {
		return false
	}
	id, err := ids.ParseAssetID(part)
	return err == nil && !id.IsZero() && id.String() == part
}

func (d *Data) checkPackages() error {
	if d.Archive != "" || d.Profile != Release || d.Engine == "" || d.Game.Module == "" || d.Game.MainScene.IsZero() || d.Target == "" || len(d.Packages) < 1 || len(d.Packages) > MaxPackages || d.Packages[0].ID != "core" {
		return errs.New(errs.AssetBadIndex, "invalid package set")
	}
	seen := map[string]bool{}
	var total, tables int64
	paths := map[string]bool{}
	for _, p := range d.Packages {
		if !validID(p.ID) || !validArchiveName(p.Archive) || seen[p.ID] || seen[p.Archive] || p.Size < 52 || p.Size > 1<<32-total {
			return errs.New(errs.AssetBadIndex, "invalid or duplicate package")
		}
		seen[p.ID], seen[p.Archive] = true, true
		if p.Table < 79 || p.Table > p.Size-52 || p.Table > (32<<20)-tables || len(p.Paths) == 0 || int64(len(p.Paths)) > p.Table/79 || len(p.Paths) > 65536-len(paths) {
			return errs.New(errs.AssetBadIndex, "invalid package table size or entry count")
		}
		for i, path := range p.Paths {
			name, ok := strings.CutPrefix(path, ArtifactsDir+"/")
			if !ok || name == "" || name == "." || name == ".." || len(path) > 512 || strings.ContainsAny(name, "/\\\x00") || paths[path] || i > 0 && path <= p.Paths[i-1] {
				return errs.New(errs.AssetBadIndex, "unsafe or duplicate package path")
			}
			paths[path] = true
		}
		tables += p.Table
		total += p.Size
	}
	if d.Generation != d.PackageGeneration() {
		return errs.New(errs.AssetBadIndex, "package generation does not match game")
	}
	return nil
}

func (d *Data) writePackages(n *aetext.Node) {
	n.Fields = append(n.Fields, integer("reader", SetVersion), text("generation", d.Generation))
	for _, p := range d.Packages {
		n.Blocks = append(n.Blocks, &aetext.Node{Head: "package", Label: p.ID, Fields: []aetext.Field{text("archive", p.Archive), integer("size", p.Size), integer("table", p.Table), strs("paths", p.Paths)}})
	}
}

func (d *Data) readPackages(n *aetext.Node, v int64) error {
	reader, hasReader := n.Field("reader")
	gen, hasGen := n.Field("generation")
	_, hasArchive := n.Field("archive")
	for _, b := range n.Blocks {
		if b.Head != "package" {
			continue
		}
		size, _ := b.Field("size")
		name, _ := b.Field("archive")
		table, _ := b.Field("table")
		paths, _ := b.Field("paths")
		if len(d.Packages) >= MaxPackages || size.Kind != aetext.VInt || name.Kind != aetext.VString || len(b.Attrs)+len(b.Blocks) != 0 || len(b.Fields) != 4 || table.Kind != aetext.VInt || paths.Kind != aetext.VList || len(paths.List) > 65536 {
			return errs.New(errs.AssetBadIndex, "invalid package descriptor")
		}
		d.Packages = append(d.Packages, Package{ID: b.Label, Archive: name.Str, Size: size.Int, Table: table.Int, Paths: getStrs(b, "paths")})
	}
	if v != SetVersion {
		if len(d.Packages) > 0 || hasReader || hasGen {
			return errs.New(errs.AssetBadIndex, "package sets require manifest version 3")
		}
		return nil
	}
	if hasArchive || !hasReader || reader.Kind != aetext.VInt || reader.Int != SetVersion || gen.Kind != aetext.VString || !hasGen {
		return errs.New(errs.AssetBadIndex, "invalid package reader or generation")
	}
	d.Generation = gen.Str
	return nil
}

// ContentSet allows a data-only update to keep saves. Playback still requires the same package generation.
func (d *Data) ContentSet() ids.ContentSet {
	if d.Generation == "" || d.Index == nil {
		return ids.ContentSet{}
	}
	h := sha256.New()
	for _, s := range []string{"aego-save-1", d.Game.Module, d.Game.ApplicationID(), d.Game.MainScene.String()} {
		h.Write([]byte(strconv.Quote(s)))
	}
	var code []string
	d.Index.Each(func(e *asset.Entry) {
		for _, a := range e.Artifacts {
			if a.Kind == asset.ArtScript || a.Kind == asset.ArtShader {
				code = append(code, e.ID.String()+strconv.Quote(string(a.Kind))+strconv.Quote(a.Hash))
			}
		}
	})
	slices.Sort(code)
	for _, s := range code {
		h.Write([]byte(s))
	}
	return ids.ContentSet{Compatibility: hex.EncodeToString(h.Sum(nil)), Generation: d.Generation}
}

package export

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/runtime/bundle"
)

type Comparison struct {
	Before     string   `json:"previousInput"`
	Bytes      int64    `json:"diskDelta"`
	Initial    int64    `json:"initialPayloadDelta"`
	NewPayload int64    `json:"newBlockBytes"`
	Settings   []string `json:"settings,omitempty"`
	Changes    []Change `json:"assets"`
}
type Change struct {
	ID       string   `json:"id"`
	Path     string   `json:"path"`
	Previous string   `json:"previousPath,omitempty"`
	Changes  []string `json:"changes"`
	Delta    int64    `json:"chargedDelta"`
}

type detail struct {
	AssetRecord
	content, encoding, packages, owners []string
	physical, logical, raw, initial     int64
}

func (r *Report) checkTotals() error {
	f, c := r.Output, r.Layout
	if f.Total < 0 || f.Binary < 0 || f.Binary > f.Total || f.Data < 0 || f.Data > f.Total-f.Binary || f.Other != f.Total-f.Binary-f.Data || r.BinarySize != f.Binary || r.DataSize != f.Data {
		return errors.New("build report file sizes do not add up")
	}
	if c.Prepared < 0 || c.Payload < 0 || c.Payload > f.Data || c.Overhead < 0 || c.Overhead > f.Data-c.Payload || c.ManifestBytes != f.Data-c.Payload-c.Overhead {
		return errors.New("manifest, overhead and payload differ from data size")
	}
	if c.ArchiveBytes != 0 && c.ArchiveBytes != f.Data-c.ManifestBytes {
		return errors.New("archive size differs from data size")
	}
	return nil
}

func (b Block) validDigest() bool {
	if b.SHA256 == "" {
		return true
	}
	raw, err := hex.DecodeString(b.SHA256)
	return err == nil && len(raw) == 32 && hex.EncodeToString(raw) == b.SHA256 && b.Hash == b.SHA256[:16] && b.Path == bundle.ArtifactsDir+"/"+b.SHA256[:24]+"."+string(b.Kind)
}

func (r *Report) details() (map[string]*detail, error) {
	if r == nil || r.Version != ReportVersion || r.Layout == nil || r.Layout.Version != 1 || r.Output == nil || r.Blocked || r.Error != "" {
		return nil, errors.New("comparison requires two successful exports with report and composition version 1")
	}
	if err := r.checkTotals(); err != nil {
		return nil, err
	}
	rows := map[string]*detail{}
	for _, a := range r.Layout.Assets {
		id, err := ids.ParseAssetID(a.ID)
		if err != nil || id.IsZero() || id.String() != a.ID || rows[a.ID] != nil {
			return nil, fmt.Errorf("invalid or duplicate asset ID %q", a.ID)
		}
		rows[a.ID] = &detail{AssetRecord: a}
	}
	var total, prepared int64
	paths := map[string]bool{}
	for _, b := range r.Layout.Blocks {
		if b.Path == "" || paths[b.Path] || !b.validDigest() || (b.Encoding != "flate" && b.Encoding != "stored") {
			return nil, fmt.Errorf("invalid or repeated block %q", b.Path)
		}
		paths[b.Path] = true
		if len(b.Owners) == 0 || b.Physical < 0 || b.Physical > r.Layout.Payload-total || b.Prepared < 0 || b.Prepared > r.Layout.Prepared-prepared {
			return nil, errors.New("invalid physical block")
		}
		total += b.Physical
		prepared += b.Prepared
		owners := strings.Join(b.Owners, ",")
		for i, id := range b.Owners {
			if i > 0 && b.Owners[i-1] >= id {
				return nil, errors.New("invalid or duplicate block owner")
			}
			d := rows[id]
			if d == nil {
				return nil, fmt.Errorf("unknown block owner %q", id)
			}
			d.raw += b.Prepared
			d.logical += b.Physical
			if i == 0 {
				d.physical += b.Physical
				if b.Startup {
					d.initial += b.Physical
				}
			}
			d.content = append(d.content, b.Path+"|"+b.Hash)
			d.packages = append(d.packages, b.Package)
			d.owners = append(d.owners, owners)
			d.encoding = append(d.encoding, b.Encoding)
		}
	}
	if total != r.Layout.Payload || prepared != r.Layout.Prepared {
		return nil, errors.New("physical block total differs from report")
	}
	for _, r := range rows {
		if r.SourceSize < 0 || r.Charged != r.physical || r.Stored != r.logical || r.Prepared != r.raw || r.Startup != r.initial {
			return nil, fmt.Errorf("asset byte counts differ from owned blocks for %s", r.ID)
		}
		slices.Sort(r.content)
		slices.Sort(r.packages)
		slices.Sort(r.owners)
		slices.Sort(r.encoding)
	}
	return rows, nil
}

// Compare matches stable IDs and compares the prepared bytes independently of archive encoding.
func Compare(prev, next *Report) (*Comparison, error) {
	if next == nil || !next.Published {
		return nil, errors.New("cannot compare an unpublished export")
	}
	return compare(prev, next)
}

func compare(prev, next *Report) (*Comparison, error) {
	if prev == nil || !prev.Published {
		return nil, errors.New("expected a published baseline report")
	}
	a, err := prev.details()
	if err != nil {
		return nil, err
	}
	b, err := next.details()
	if err != nil {
		return nil, err
	}
	c := &Comparison{Before: prev.Inputs, Bytes: next.Output.Total - prev.Output.Total}
	if prev.RuntimeInputs != "" && next.RuntimeInputs != "" && prev.RuntimeInputs != next.RuntimeInputs {
		c.Settings = append(c.Settings, "runtime")
	}
	if prev.Engine != next.Engine {
		c.Settings = append(c.Settings, "engine")
	}
	if prev.Target != next.Target {
		c.Settings = append(c.Settings, "target")
	}
	if prev.Split != next.Split || prev.SinglePackage != next.SinglePackage {
		c.Settings = append(c.Settings, "packages")
	}
	if prev.TrimPrefabs != next.TrimPrefabs || prev.PrefabFolders != next.PrefabFolders {
		c.Settings = append(c.Settings, "prefabs")
	}
	if prev.Stored != next.Stored {
		c.Settings = append(c.Settings, "compression")
	}
	if prev.MaxBytes != next.MaxBytes {
		c.Settings = append(c.Settings, "maxBytes")
	}
	if prev.AppID != next.AppID {
		c.Settings = append(c.Settings, "appId")
	}
	if prev.GameVersion != next.GameVersion {
		c.Settings = append(c.Settings, "gameVersion")
	}
	if prev.StartScene != next.StartScene {
		c.Settings = append(c.Settings, "startScene")
	}
	if prev.StartMuted != next.StartMuted {
		c.Settings = append(c.Settings, "startMuted")
	}
	if prev.PresetID != next.PresetID {
		c.Settings = append(c.Settings, "preset")
	}
	if !maps.Equal(prev.DefaultSources, next.DefaultSources) || prev.DefaultsHash != next.DefaultsHash && prev.DefaultsHash != "" && next.DefaultsHash != "" {
		c.Settings = append(c.Settings, "defaults")
	}
	if prev.Profile != next.Profile {
		c.Settings = append(c.Settings, "profile")
	}
	if !slices.Equal(prev.Modules, next.Modules) {
		c.Settings = append(c.Settings, "modules")
	}
	old := map[string]Block{}
	type relocation struct{ archive, encoding, shared, content bool }
	changed := map[string]relocation{}
	for _, x := range prev.Layout.Blocks {
		old[x.Path] = x
		if x.Startup {
			c.Initial -= x.Physical
		}
	}
	for _, x := range next.Layout.Blocks {
		y, ok := old[x.Path]
		same := ok && x.Hash == y.Hash && (x.SHA256 == "" || y.SHA256 == "" || x.SHA256 == y.SHA256)
		if ok {
			shared := !slices.Equal(x.Owners, y.Owners)
			for _, id := range x.Owners {
				if _, had := slices.BinarySearch(y.Owners, id); !had {
					continue
				}
				move := changed[id]
				move.archive = move.archive || x.Package != y.Package
				move.content = move.content || !same
				move.encoding = move.encoding || x.Encoding != y.Encoding || same && x.Physical != y.Physical
				move.shared = move.shared || shared
				changed[id] = move
			}
		}
		if !same || x.Encoding != y.Encoding || x.Physical != y.Physical {
			c.NewPayload += x.Physical
		}
		if x.Startup {
			c.Initial += x.Physical
		}
	}
	for id, x := range a {
		y := b[id]
		d := Change{ID: id, Path: x.Source, Delta: -x.Charged}
		if y == nil {
			d.Changes = []string{"removed"}
		} else {
			d.Delta += y.Charged
			if x.Source != y.Source {
				d.Previous, d.Path = x.Source, y.Source
				d.Changes = append(d.Changes, "moved")
			}
			if x.Bundle != y.Bundle {
				d.Changes = append(d.Changes, "bundle")
			}
			if changed[id].archive || !slices.Equal(x.packages, y.packages) && len(x.packages) == len(y.packages) {
				d.Changes = append(d.Changes, "package")
			}
			if x.Importer != y.Importer || x.Version != y.Version {
				d.Changes = append(d.Changes, "importer")
			}
			if !slices.Equal(x.Dependencies, y.Dependencies) {
				d.Changes = append(d.Changes, "dependencies")
			}
			if changed[id].content || x.Kind != y.Kind || !slices.Equal(x.content, y.content) {
				d.Changes = append(d.Changes, "content")
			} else if x.Input != y.Input && x.Importer == y.Importer && x.Version == y.Version {
				d.Changes = append(d.Changes, "inputs")
			}
			if changed[id].encoding || !slices.Equal(x.encoding, y.encoding) && len(x.encoding) == len(y.encoding) {
				d.Changes = append(d.Changes, "compression")
			}
			if x.Startup != y.Startup {
				d.Changes = append(d.Changes, "startup")
			}
			if changed[id].shared || !slices.Equal(x.owners, y.owners) && len(x.owners) == len(y.owners) {
				d.Changes = append(d.Changes, "sharing")
			}
		}
		if len(d.Changes) > 0 {
			c.Changes = append(c.Changes, d)
		}
	}
	for id, y := range b {
		if a[id] == nil {
			c.Changes = append(c.Changes, Change{ID: id, Path: y.Source, Changes: []string{"added"}, Delta: y.Charged})
		}
	}
	slices.SortFunc(c.Changes, func(x, y Change) int { return strings.Compare(x.ID, y.ID) })
	return c, nil
}

func ReadReport(path string) (*Report, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 64<<20 {
		return nil, errors.New("expected a build report of at most 64 MiB")
	}
	dec := json.NewDecoder(io.LimitReader(f, st.Size()))
	var r Report
	if err = dec.Decode(&r); err != nil {
		return nil, err
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data in build report")
	}
	if !r.Published {
		return nil, errors.New("expected a published build report")
	}
	if _, err = r.details(); err != nil {
		return nil, err
	}
	return &r, nil
}

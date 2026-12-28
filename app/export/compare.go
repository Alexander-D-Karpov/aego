package export

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/ids"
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
	content, encoding []string
}

func (r *Report) details() (map[string]*detail, error) {
	if r == nil || r.Version != ReportVersion || r.Layout == nil || r.Layout.Version != 1 || r.Output == nil || r.Blocked || r.Error != "" {
		return nil, errors.New("comparison requires two successful exports with report and composition version 1")
	}
	rows := map[string]*detail{}
	for _, a := range r.Layout.Assets {
		id, err := ids.ParseAssetID(a.ID)
		if err != nil || id.IsZero() || id.String() != a.ID || rows[a.ID] != nil {
			return nil, fmt.Errorf("invalid or duplicate asset ID %q", a.ID)
		}
		rows[a.ID] = &detail{AssetRecord: a}
	}
	var total int64
	for _, b := range r.Layout.Blocks {
		if len(b.Owners) == 0 || b.Physical < 0 || b.Physical > r.Layout.Payload-total {
			return nil, errors.New("invalid physical block")
		}
		total += b.Physical
		for _, id := range b.Owners {
			d := rows[id]
			if d == nil {
				return nil, fmt.Errorf("unknown block owner %q", id)
			}
			d.content = append(d.content, b.Path)
			d.encoding = append(d.encoding, b.Encoding)
		}
	}
	if total != r.Layout.Payload {
		return nil, errors.New("physical block total differs from report")
	}
	for _, r := range rows {
		slices.Sort(r.content)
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
	if prev.Split != next.Split {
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
	if prev.StartMuted != next.StartMuted {
		c.Settings = append(c.Settings, "startMuted")
	}
	if prev.Profile != next.Profile {
		c.Settings = append(c.Settings, "profile")
	}
	if !slices.Equal(prev.Modules, next.Modules) {
		c.Settings = append(c.Settings, "modules")
	}
	old := map[string]Block{}
	for _, x := range prev.Layout.Blocks {
		old[x.Path] = x
		if x.Startup {
			c.Initial -= x.Physical
		}
	}
	for _, x := range next.Layout.Blocks {
		y, ok := old[x.Path]
		if !ok || x.Encoding != y.Encoding || x.Physical != y.Physical {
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
			if x.Importer != y.Importer || x.Version != y.Version {
				d.Changes = append(d.Changes, "importer")
			}
			if !slices.Equal(x.Dependencies, y.Dependencies) {
				d.Changes = append(d.Changes, "dependencies")
			}
			if x.Kind != y.Kind || !slices.Equal(x.content, y.content) {
				d.Changes = append(d.Changes, "content")
			} else if x.Input != y.Input && x.Importer == y.Importer && x.Version == y.Version {
				d.Changes = append(d.Changes, "inputs")
			}
			if !slices.Equal(x.encoding, y.encoding) && len(x.encoding) == len(y.encoding) {
				d.Changes = append(d.Changes, "compression")
			}
			if x.Startup != y.Startup {
				d.Changes = append(d.Changes, "startup")
			}
			if x.Stored-x.Charged != y.Stored-y.Charged {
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

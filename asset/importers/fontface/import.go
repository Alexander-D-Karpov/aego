// Package fontface prepares outline fonts with all contextual substitutions intact.
package fontface

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/format/fontpack"
	"go.akarpov.ru/aego/render/text/shaped"
)

type Importer struct{}

func (Importer) ImportErrorCode() string { return asset.CodeGameDocument }

func (Importer) ID() string                  { return string(asset.ArtFont) }
func (Importer) Version() int                { return fontpack.Version }
func (Importer) Extensions() []string        { return []string{".ttf", ".otf", ".aefamily"} }
func (Importer) WorkingSourcePreview() bool  { return true }
func (Importer) SourceEditLimit() int64      { return fontpack.MaxBytes }
func (Importer) Defaults() pipeline.Settings { return pipeline.Settings{} }

func (Importer) SourceDependencies() bool { return true }

func (Importer) CacheSalt(c *pipeline.ImportContext) ([]byte, error) {
	if strings.EqualFold(filepath.Ext(c.Path), ".aefamily") {
		_, err := family(c)
		return nil, err
	}
	if c.Read == nil {
		return nil, nil
	}
	b, err := c.Read(c.Path + ".license.txt")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if len(b) > fontpack.MaxNotice {
		return nil, fmt.Errorf("font license exceeds %d bytes", fontpack.MaxNotice)
	}
	return b, err
}

func family(c *pipeline.ImportContext) (fontpack.Profile, error) {
	p, err := fontpack.ParseProfile(c.Source)
	if err != nil {
		return p, err
	}
	for _, id := range p.IDs() {
		if id == c.ID {
			return p, fmt.Errorf("a font profile cannot reference itself")
		}
		if c.SourcePath != nil {
			path, ok := c.SourcePath(id)
			switch strings.ToLower(filepath.Ext(path)) {
			case ".ttf", ".otf":
			default:
				ok = false
			}
			if !ok {
				return p, fmt.Errorf("font profile requires a TTF or OTF face for %s", id)
			}
		}
	}
	return p, nil
}

func (imp Importer) Import(c *pipeline.ImportContext) (*pipeline.Result, error) {
	if strings.EqualFold(filepath.Ext(c.Path), ".aefamily") {
		p, err := family(c)
		if err != nil {
			return nil, err
		}
		data, err := p.Binary()
		if err != nil {
			return nil, err
		}
		return &pipeline.Result{Kind: asset.ArtFont, Deps: p.IDs(), Artifacts: []pipeline.Produced{{Kind: asset.ArtFont, Data: data}}}, nil
	}
	notice, err := imp.CacheSalt(c)
	if err != nil {
		return nil, err
	}
	prepared, err := fontpack.Encode(c.Source, notice)
	if err != nil {
		return nil, err
	}
	if _, err = shaped.Open(prepared); err != nil {
		return nil, err
	}
	return &pipeline.Result{Kind: asset.ArtFont, Artifacts: []pipeline.Produced{{Kind: asset.ArtFont, Data: prepared}}}, nil
}

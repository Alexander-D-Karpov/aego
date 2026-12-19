// Package fontface prepares outline fonts with all contextual substitutions intact.
package fontface

import (
	"aego/asset"
	"aego/asset/pipeline"
	"aego/format/fontpack"
	"aego/render/text/shaped"
	"errors"
	"fmt"
	"io/fs"
)

type Importer struct{}

func (Importer) ID() string                  { return string(asset.ArtFont) }
func (Importer) Version() int                { return fontpack.Version }
func (Importer) Extensions() []string        { return []string{".ttf", ".otf"} }
func (Importer) Defaults() pipeline.Settings { return pipeline.Settings{} }
func (Importer) CacheSalt(c *pipeline.ImportContext) ([]byte, error) {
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

func (imp Importer) Import(c *pipeline.ImportContext) (*pipeline.Result, error) {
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

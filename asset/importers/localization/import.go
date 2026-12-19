// Package localization imports a project's translation catalog and media dependencies.
package localization

import (
	"aego/asset"
	"aego/asset/pipeline"
	"aego/format/locales"
	"fmt"
)

type Importer struct{}

func (Importer) ID() string                  { return string(asset.ArtLocales) }
func (Importer) Version() int                { return locales.Version }
func (Importer) Extensions() []string        { return []string{".aeloc"} }
func (Importer) Defaults() pipeline.Settings { return pipeline.Settings{} }
func (Importer) WorkingSourcePreview() bool  { return true }
func (Importer) SourceEditLimit() int64      { return locales.MaxSource }
func (Importer) Import(ctx *pipeline.ImportContext) (*pipeline.Result, error) {
	p, err := locales.Parse(ctx.Source)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ctx.Path, err)
	}
	data, err := p.Binary()
	if err != nil {
		return nil, err
	}
	result := &pipeline.Result{Kind: asset.ArtLocales, Artifacts: []pipeline.Produced{{Kind: asset.ArtLocales, Data: data}}}
	for _, r := range p.Resources {
		if r.ID == ctx.ID {
			return nil, fmt.Errorf("%s refers to itself", ctx.Path)
		}
		if r.Optional && ctx.SourcePath != nil {
			if _, ok := ctx.SourcePath(r.ID); !ok {
				continue
			}
		}
		result.Deps = append(result.Deps, r.ID)
	}
	return result, nil
}

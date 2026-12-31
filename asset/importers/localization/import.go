// Package localization imports a project's translation catalog and media dependencies.
package localization

import (
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/format/locales"
)

type Importer struct{}

func (Importer) ImportErrorCode() string { return asset.CodeGameDocument }

func (Importer) ID() string                  { return string(asset.ArtLocales) }
func (Importer) Version() int                { return locales.Version }
func (Importer) Extensions() []string        { return []string{".aeloc"} }
func (Importer) Defaults() pipeline.Settings { return pipeline.Settings{} }
func (Importer) WorkingSourcePreview() bool  { return true }
func (Importer) SourceEditLimit() int64      { return locales.MaxSource }

func (Importer) SourceDependencies() bool { return true }

// An optional resource joins the dependency graph as soon as its source appears.
func (Importer) CacheSalt(ctx *pipeline.ImportContext) ([]byte, error) {
	if ctx.SourcePath == nil {
		return nil, nil
	}
	p, err := locales.Parse(ctx.Source)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ctx.Path, err)
	}
	var present []byte
	for _, r := range p.Resources {
		if r.Optional {
			if _, ok := ctx.SourcePath(r.ID); ok {
				present = append(present, 1)
			} else {
				present = append(present, 0)
			}
		}
	}
	return present, nil
}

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

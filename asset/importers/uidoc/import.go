// Package uidoc prepares UI documents and their asset edges for export.
package uidoc

import (
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/format/uidoc"
)

type Importer struct{}

func (Importer) ImportErrorCode() string { return asset.CodeGameDocument }

func (Importer) ID() string                  { return string(asset.ArtUIDocument) }
func (Importer) Version() int                { return uidoc.Version }
func (Importer) Extensions() []string        { return []string{".aeui"} }
func (Importer) Defaults() pipeline.Settings { return pipeline.Settings{} }
func (Importer) WorkingSourcePreview() bool  { return true }
func (Importer) SourceEditLimit() int64      { return uidoc.MaxSource }

// The payload stores IDs. Export verifies each referenced artifact separately.
func (Importer) SourceDependencies() bool                          { return true }
func (Importer) CacheSalt(*pipeline.ImportContext) ([]byte, error) { return nil, nil }

func (Importer) Import(ctx *pipeline.ImportContext) (*pipeline.Result, error) {
	d, err := uidoc.Parse(ctx.Source, ctx.Path)
	if err != nil {
		return nil, err
	}
	for _, dep := range d.Dependencies {
		if dep == ctx.ID {
			return nil, fmt.Errorf("%s: UI document references itself", ctx.Path)
		}
	}
	data := d.Binary()
	if len(data) > uidoc.MaxArtifact {
		return nil, fmt.Errorf("%s: UI artifact exceeds %d bytes", ctx.Path, uidoc.MaxArtifact)
	}
	return &pipeline.Result{Kind: asset.ArtUIDocument, Deps: d.Dependencies, Artifacts: []pipeline.Produced{{Kind: asset.ArtUIDocument, Data: data}}}, nil
}

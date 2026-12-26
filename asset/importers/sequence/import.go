// Package sequence imports cinematic sequences into the shared artifact store.
package sequence

import (
	"fmt"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	timeline "go.akarpov.ru/aego/format/sequence"
)

type Importer struct{}

func (Importer) ID() string                                        { return string(asset.ArtSequence) }
func (Importer) Version() int                                      { return timeline.Version }
func (Importer) Extensions() []string                              { return []string{".aesequence"} }
func (Importer) Defaults() pipeline.Settings                       { return pipeline.Settings{} }
func (Importer) WorkingSourcePreview() bool                        { return true }
func (Importer) SourceEditLimit() int64                            { return timeline.MaxSource }
func (Importer) ImportErrorCode() string                           { return asset.CodeSequence }
func (Importer) SourceDependencies() bool                          { return true }
func (Importer) CacheSalt(*pipeline.ImportContext) ([]byte, error) { return nil, nil }
func (Importer) Import(ctx *pipeline.ImportContext) (*pipeline.Result, error) {
	d, err := timeline.Parse(ctx.Source, ctx.Path)
	if err != nil {
		return nil, err
	}
	deps := d.Program().Dependencies()
	for _, id := range deps {
		if id == ctx.ID {
			return nil, fmt.Errorf("%s: sequence cannot depend on itself", ctx.Path)
		}
	}
	return &pipeline.Result{Kind: asset.ArtSequence, Deps: deps, Artifacts: []pipeline.Produced{{Kind: asset.ArtSequence, Data: d.Binary()}}}, nil
}

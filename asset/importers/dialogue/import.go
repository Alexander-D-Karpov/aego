// Package dialogue imports dialogue graphs into the shared artifact store.
package dialogue

import (
	"fmt"

	"aego/asset"
	"aego/asset/pipeline"
	graph "aego/format/dialogue"
)

type Importer struct{}

func (Importer) ID() string                                        { return string(asset.ArtDialogue) }
func (Importer) Version() int                                      { return graph.Version }
func (Importer) Extensions() []string                              { return []string{".aedialogue"} }
func (Importer) Defaults() pipeline.Settings                       { return pipeline.Settings{} }
func (Importer) WorkingSourcePreview() bool                        { return true }
func (Importer) SourceEditLimit() int64                            { return graph.MaxSource }
func (Importer) ImportErrorCode() string                           { return asset.CodeDialogue }
func (Importer) SourceDependencies() bool                          { return true }
func (Importer) CacheSalt(*pipeline.ImportContext) ([]byte, error) { return nil, nil }
func (Importer) Import(ctx *pipeline.ImportContext) (*pipeline.Result, error) {
	d, err := graph.Parse(ctx.Source, ctx.Path)
	if err != nil {
		return nil, err
	}
	deps := d.Graph().Dependencies()
	for _, id := range deps {
		if id == ctx.ID {
			return nil, fmt.Errorf("%s: screen cannot refer to its own dialogue", ctx.Path)
		}
	}
	return &pipeline.Result{Kind: asset.ArtDialogue, Deps: deps, Artifacts: []pipeline.Produced{{Kind: asset.ArtDialogue, Data: d.Binary()}}}, nil
}

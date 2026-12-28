package tileset

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
)

const (
	ID      = "tileset"
	Version = 2
)

type Importer struct{}

func New() Importer { return Importer{} }

func (Importer) ID() string                  { return ID }
func (Importer) SourceDependencies() bool    { return true }
func (Importer) Version() int                { return Version }
func (Importer) Extensions() []string        { return []string{".aetileset"} }
func (Importer) Defaults() pipeline.Settings { return pipeline.Settings{} }
func (Importer) WorkingSourcePreview() bool  { return true }
func (Importer) SourceEditLimit() int64      { return 16 << 20 }

func (Importer) Import(ctx *pipeline.ImportContext) (*pipeline.Result, error) {
	doc, err := asset.ParseTileSet(ctx.Source, ctx.Path)
	if err != nil {
		return nil, err
	}
	bin, err := asset.EncodeTileSet(doc)
	if err != nil {
		return nil, err
	}
	return &pipeline.Result{
		Kind: asset.ArtTileSet,
		Deps: doc.Deps(),
		Artifacts: []pipeline.Produced{
			{Kind: asset.ArtTileSet, Data: bin},
		},
	}, nil
}

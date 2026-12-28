package tileset

import (
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
)

// Stamp retains the editable placement and publishes TileSet dependencies.
type Stamp struct{}

func (Stamp) ID() string                  { return "stamp" }
func (Stamp) SourceDependencies() bool    { return true }
func (Stamp) Version() int                { return 1 }
func (Stamp) Extensions() []string        { return []string{".aestamp"} }
func (Stamp) Defaults() pipeline.Settings { return pipeline.Settings{} }
func (Stamp) WorkingSourcePreview() bool  { return true }
func (Stamp) SourceEditLimit() int64      { return asset.MaxStampBytes }
func (Stamp) Import(ctx *pipeline.ImportContext) (*pipeline.Result, error) {
	s, err := asset.DecodeStamp(ctx.Source)
	if err != nil {
		return nil, err
	}
	deps, err := s.Dependencies()
	if err != nil {
		return nil, err
	}
	return &pipeline.Result{Kind: asset.ArtStamp, Deps: deps, Artifacts: []pipeline.Produced{{Kind: asset.ArtStamp, Data: ctx.Source}}}, nil
}

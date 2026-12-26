//go:build !aego_runtime

package audio

import (
	"errors"
	"slices"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/modules/audio/core/mix"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/scene"
)

// NewOfflinePreview gives an editor or a headless audition its own mixer without opening an audio device.
func NewOfflinePreview(cfg mix.Config) (*Module, error) {
	m := New()
	if cfg.Buses == nil {
		cfg.Buses = BusDescs()
	}
	mx, err := mix.New(cfg)
	if err != nil {
		return nil, err
	}
	m.routes, m.mixer = cfg.Buses, mx
	return m, nil
}

// LoadPreviewScore resolves the same typed data as PlayScore, including inherited fields.
func LoadPreviewScore(src asset.DataSource, id ids.AssetID) (*scene.Types, *MusicScore, error) {
	types := scene.NewTypes(schema.NewRegistry())
	if err := registerScore(module.New(types, nil)); err != nil {
		return nil, nil, err
	}
	if err := types.Schema().Freeze(); err != nil {
		return nil, nil, err
	}
	score, err := data.Get[MusicScore](data.NewLibrary(types.Schema(), src), id)
	return types, score, err
}

// ScorePreview confines transport commands to a single audition and never registers a gameplay world.
type ScorePreview struct{ service *Service }

func (m *Module) PreviewScore(types *scene.Types, res asset.Resolver, id ids.AssetID, source *MusicScore, section string) (ScorePreview, error) {
	if m == nil || m.mixer == nil {
		return ScorePreview{}, errNoOutput
	}
	if source == nil || types == nil || res == nil || id.IsZero() {
		return ScorePreview{}, errors.New("audio: missing score document")
	}
	if len(m.worlds) != 0 {
		return ScorePreview{}, errors.New("audio: stop game playback before previewing music")
	}
	if err := source.Check(nil, nil); err != nil {
		return ScorePreview{}, err
	}
	score := *source
	score.Sections = slices.Clone(source.Sections)
	score.Stems = slices.Clone(source.Stems)
	score.Markers = slices.Clone(source.Markers)
	score.Transitions = slices.Clone(source.Transitions)
	if err := m.StopPreview(); err != nil {
		return ScorePreview{}, err
	}
	sc := scene.New(types, res, scene.Options{InitialNodes: 1})
	s := NewService(m, sc, engine.NewWorld("Music preview"))
	if err := s.beginScore(id, &score, section, 0, nil); err != nil {
		s.drop(true, 0)
		return ScorePreview{}, err
	}
	m.scorePreview = s
	return ScorePreview{s}, nil
}

func (p ScorePreview) Active() bool { return p.service != nil && p.service.m.scorePreview == p.service }
func (p ScorePreview) Stop() {
	if p.Active() {
		p.service.m.stopScorePreview()
	}
}
func (p ScorePreview) Status() MusicStatus {
	if p.Active() {
		return p.service.MusicStatus()
	}
	return MusicStatus{}
}
func (p ScorePreview) Section(id string) error {
	if !p.Active() {
		return errNoOutput
	}
	return p.service.changeSection(id, 0)
}
func (p ScorePreview) Cancel() error {
	if !p.Active() {
		return errNoOutput
	}
	return p.service.CancelSection(0)
}
func (p ScorePreview) Stems() []MusicStem {
	if p.Active() && p.service.score.current != nil {
		return slices.Clone(p.service.score.current.stems)
	}
	return nil
}
func (p ScorePreview) Stem(id string, enabled bool) bool {
	return p.Active() && p.service.Stem(id, enabled, .03)
}

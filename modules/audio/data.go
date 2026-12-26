package audio

import (
	"errors"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/modules/dataasset/data"
	"go.akarpov.ru/aego/script/bind"
)

func audioLibrary(c *bind.Ctx) (*data.Library, error) {
	if c.Scene == nil {
		return nil, data.ErrNoSource
	}
	src, ok := c.Scene.Resolver().(asset.DataSource)
	if !ok {
		return nil, data.ErrNoSource
	}
	return data.NewLibrary(c.Scene.Registry(), src), nil
}

// Only fixed-size values cross the script boundary. Playback resolves the complete score.
type scoreInfo struct {
	SectionCount, StemCount, MarkerCount, TransitionCount int
}

func describeScore(score *MusicScore) *scoreInfo {
	return &scoreInfo{len(score.Sections), len(score.Stems), len(score.Markers), len(score.Transitions)}
}

func bindAudioData[T, V any](b *bind.Registry, name, fullName, doc string, view func(*T) *V) error {
	_, err := bind.DataAccess[V](b, name, bind.DataLoaders[V]{
		Record: func(c *bind.Ctx, id ids.AssetID) (*V, error) {
			l, err := audioLibrary(c)
			if err != nil {
				return nil, err
			}
			value, err := data.Get[T](l, id)
			if err != nil {
				return nil, err
			}
			return view(value), nil
		},
		Row: func(c *bind.Ctx, id ids.AssetID, row string) (*V, bool, error) {
			l, err := audioLibrary(c)
			if err != nil {
				return nil, false, err
			}
			value, ok, err := data.Row[T](l, id, row)
			if err != nil || !ok {
				return nil, false, err
			}
			return view(value), true, nil
		},
		Rows: func(c *bind.Ctx, id ids.AssetID) (int, error) {
			l, err := audioLibrary(c)
			if err != nil {
				return 0, err
			}
			t, err := l.Table(id)
			if err != nil {
				return 0, err
			}
			if t.Type.FullName != fullName {
				return 0, errors.New("table " + id.Short() + " holds " + t.Type.FullName + ", not " + fullName)
			}
			return len(t.IDs), nil
		},
	}, bind.Doc(doc))
	return err
}

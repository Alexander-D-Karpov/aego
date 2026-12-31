package pipeline

import (
	"path"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/audiosidecar"
)

// Source metadata is shared by importer, Inspector and semantic mutations. Runtime loaders continue to consume prepared artifacts only.
const MetaVersion = asset.MetaVersion
const MetaSuffix = asset.MetaSuffix

type Settings = asset.ImportSettings
type SubAsset = asset.SourceFrame
type Meta = asset.SourceMeta

var NewMeta = asset.NewSourceMeta

// ParseMeta keeps the v1 reader strict and opts in to edited audio for the supported source extensions.
func ParseMeta(raw []byte, name string) (*Meta, error) {
	source := strings.TrimSuffix(name, MetaSuffix)
	switch strings.ToLower(path.Ext(source)) {
	case ".wav", ".ogg":
		guarded, err := audiosidecar.NeedsGuardedPreview(raw, source)
		if err != nil {
			return nil, err
		}
		if guarded {
			return audiosidecar.ParseEdited(raw, source)
		}
	}
	return asset.ParseSourceMeta(raw, name)
}

var WriteMeta = asset.MarshalSourceMeta
var canonicalSubs = asset.MarshalSourceFrames
var canonicalSettings = asset.MarshalImportSettings

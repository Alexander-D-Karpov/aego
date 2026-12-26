package asset

import "go.akarpov.ru/aego/asset/metadata"

const (
	MetaVersion         = metadata.MetaVersion
	MetaSuffix          = metadata.MetaSuffix
	SourceSettingsBlock = metadata.SourceSettingsBlock
)

type ImportSettings = metadata.ImportSettings
type SourceFrame = metadata.SourceFrame
type SourceMeta = metadata.SourceMeta

func NewSourceMeta(importer string, version int, defaults ImportSettings) *SourceMeta {
	return metadata.NewSourceMeta(importer, version, defaults)
}

func ParseSourceMeta(src []byte, name string) (*SourceMeta, error) {
	return metadata.ParseSourceMeta(src, name)
}
func MarshalSourceMeta(m *SourceMeta) []byte        { return metadata.MarshalSourceMeta(m) }
func MarshalSourceFrames(subs []SourceFrame) []byte { return metadata.MarshalSourceFrames(subs) }
func MarshalImportSettings(s ImportSettings) []byte { return metadata.MarshalImportSettings(s) }

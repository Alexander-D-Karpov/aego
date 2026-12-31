package services

import (
	"context"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/project"
)

type ExportRequest struct {
	Application                              project.BuildApplication
	TrimPrefabs                              bool
	PrefabFolders                            string
	CheckOnly                                bool
	PresetID                                 string
	MaxBytes                                 int64
	SinglePackage, Split, Stored, StartMuted bool
	Context                                  context.Context `json:"-"`
	Target                                   string
	Profile                                  string
	Out                                      string
}

type ExportAsset struct {
	ID                    ids.AssetID
	Path, Bundle          string
	Size, Stored, Charged int64
	Root                  string
	Parent                ids.AssetID
	OtherParents          int
	Startup               int64
	Shared                bool
	Change                string
	Delta                 int64
}

type ExportReport struct {
	Compare  func(previous *ExportReport) ([]ExportAsset, error) `json:"-"`
	Snapshot any                                                 `json:"-"`

	Assets    []ExportAsset
	Published bool
	Out       string
	Lines     [][2]string
	Issues    []problems.Diagnostic
	Blocked   bool
}

// ExportProfiles lets an exporter opt into additional modes beyond Development and Release.
type ExportProfiles interface {
	Profiles() []string
}

type Exporter interface {
	Targets() []string
	Out(target, profile string) string
	Prepare() any
	Check(prep any, profile string) []problems.Diagnostic
	Export(prep any, req ExportRequest, progress func(float32, string)) (ExportReport, error)
	Reveal(path string) error
}

type ContentVersion struct {
	Name, Size, Keep string
	Pinned           bool
}

type ContentUsage struct {
	Total, Removable string
	Versions         []ContentVersion
}

type ContentStore interface {
	ContentUsage(ctx context.Context, folder string) (ContentUsage, error)
	PinContent(ctx context.Context, folder, version string, keep bool) error
	RemoveContent(ctx context.Context, folder, name string) error
}

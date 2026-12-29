package edit

import (
	"context"

	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/editor/core/services"
)

func (*exporter) ContentUsage(ctx context.Context, folder string) (services.ContentUsage, error) {
	cache, err := content.Cache(ctx, folder)
	if err != nil {
		return services.ContentUsage{}, err
	}
	report := services.ContentUsage{Total: export.Bytes(cache.Bytes), Removable: export.Bytes(cache.Removable)}
	for _, e := range cache.Entries {
		report.Versions = append(report.Versions, services.ContentVersion{Name: e.Name, Size: export.Bytes(e.Bytes), Keep: e.Keep, Pinned: e.Pinned})
	}
	return report, nil
}
func (*exporter) PinContent(ctx context.Context, folder, version string, keep bool) error {
	return content.Pin(ctx, folder, version, keep)
}
func (*exporter) RemoveContent(ctx context.Context, folder, name string) error {
	return content.RemoveCached(ctx, folder, name)
}

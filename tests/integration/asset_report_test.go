//go:build aego_export_smoke && !js

package integration

import (
	"path/filepath"
	"testing"

	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/panels/export"
)

func TestWebReportNavigation(t *testing.T) {
	const src = "scripts/radio/receiver.aes"
	s, _, _, _ := setupCodeFixture(t, "last-signal", src, src)
	x := s.App.AgentExporter()
	req := services.ExportRequest{Target: "web", Profile: export.Release, Split: true, Out: filepath.Join(t.TempDir(), "web"), Context: t.Context()}
	report, err := x.Export(x.Prepare(), req, nil)
	if err != nil || report.Blocked || !report.Published {
		t.Fatalf("export: %v %+v", err, report.Issues)
	}
	verifyBuildNavigation(t, s, src, report)
}

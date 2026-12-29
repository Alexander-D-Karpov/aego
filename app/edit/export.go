package edit

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"go.akarpov.ru/aego/app/bootstrap"
	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/stats"
	"go.akarpov.ru/aego/editor/core/services"
	"go.akarpov.ru/aego/editor/core/sysopen"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/project"
)

type exporter struct {
	metrics      *stats.Diagnostics
	preview      webPreview
	agentPreview webPreview
	p            *project.Project
	pl           *pipeline.Pipeline
	engine       string
	dirtySources func() []string
}

func newExporter(p *project.Project, pl *pipeline.Pipeline, metrics *stats.Diagnostics, dirtySources func() []string) services.Exporter {
	if pl == nil {
		return nil
	}
	root, err := projects.EngineRoot("")
	if err != nil {
		return nil
	}
	return &exporter{p: p, metrics: metrics, pl: pl, engine: root, dirtySources: dirtySources}
}

func (x *exporter) Profiles() []string {
	return project.BuildModes()
}

func (x *exporter) Targets() []string {
	return export.Targets()
}

func (x *exporter) Out(target, profile string) string {
	t, err := export.ParseTarget(target)
	if err != nil {
		return ""
	}
	prof, err := export.ParseProfile(profile)
	if err != nil {
		return ""
	}
	return export.DefaultOut(x.p, t, prof)
}

func (x *exporter) Prepare() any {
	snapshot := export.Take(x.pl)
	snapshot.BindProject(x.p)
	if x.dirtySources != nil {
		snapshot.DirtySources = slices.Clone(x.dirtySources())
		slices.Sort(snapshot.DirtySources)
		snapshot.DirtySources = slices.Compact(snapshot.DirtySources)
	}
	return snapshot
}

// PrepareSaved uses only the saved artifacts explicitly selected for this export.
func (x *exporter) PrepareSaved(paths map[string]bool) any {
	s := x.Prepare().(*export.Snapshot)
	keep := s.DirtySources[:0]
	for _, rel := range s.DirtySources {
		if !paths[rel] {
			keep = append(keep, rel)
		}
	}
	s.DirtySources = keep
	return s
}

func (x *exporter) Check(prep any, profile string) []problems.Diagnostic {
	snap, ok := prep.(*export.Snapshot)
	if !ok {
		return nil
	}
	prof, err := export.ParseProfile(profile)
	if err != nil {
		return nil
	}
	p := snap.ProjectOr(x.p)
	return export.CheckSnapshot(p, snap, prof, bootstrap.NeedsNative(p))
}

func (x *exporter) Export(prep any, req services.ExportRequest, progress func(float32, string)) (services.ExportReport, error) {
	snap, _ := prep.(*export.Snapshot)
	start := time.Now()
	rep, err := export.Export(export.Options{
		Application: req.Application,
		TrimPrefabs: req.TrimPrefabs, PrefabFolders: req.PrefabFolders, CheckOnly: req.CheckOnly, PresetID: req.PresetID, Split: req.Split, SinglePackage: req.SinglePackage, Stored: req.Stored, MaxBytes: req.MaxBytes, StartMuted: req.StartMuted,
		Context: req.Context, Project: snap.ProjectOr(x.p), Engine: x.engine, Target: req.Target, Profile: req.Profile, Out: req.Out,
		Snapshot: snap, Progress: progress,
	})
	if !req.CheckOnly {
		x.metrics.Duration(stats.Build, time.Since(start))
		if err != nil {
			x.metrics.Count(stats.BuildFailed)
		}
	}
	var out services.ExportReport
	if rep != nil {
		out = services.ExportReport{Out: rep.Out, Lines: rep.Lines(), Issues: rep.Diagnostics, Blocked: rep.Blocked, Published: rep.Published}
		if rep.Layout != nil {
			out.Assets = assetRows(rep.Layout)
			out.Snapshot = rep
			out.Compare = func(previous *services.ExportReport) ([]services.ExportAsset, error) {
				before, _ := previous.Snapshot.(*export.Report)
				diff, err := export.Compare(before, rep)
				if err != nil {
					return nil, err
				}
				var changes []services.ExportAsset
				for _, c := range diff.Changes {
					id, err := ids.ParseAssetID(c.ID)
					if err != nil {
						return nil, err
					}
					label := c.Path
					if c.Previous != "" {
						label = c.Previous + " → " + label
					}
					changes = append(changes, services.ExportAsset{ID: id, Path: label, Change: strings.Join(c.Changes, ", "), Delta: c.Delta})
				}
				return changes, nil
			}
		}
	}
	return out, err
}

func (x *exporter) Reveal(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("explorer", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}

func (x *exporter) CloseAgentPreview() { x.agentPreview.close() }
func (x *exporter) Close()             { x.preview.close(); x.CloseAgentPreview() }

func (x *exporter) RunVerified(out, target string, want [32]byte, valid func() bool) error {
	if _, err := export.Launchable(x.p, target, out); err != nil {
		return err
	}
	dir, err := export.VerifiedCopy(out, want)
	if err != nil {
		return err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if !valid() {
		cleanup()
		return errors.New("export request expired")
	}
	path, err := export.Launchable(x.p, target, dir)
	if err != nil {
		cleanup()
		return err
	}
	t, _ := export.ParseTarget(target)
	if t.Web() {
		u, err := x.agentPreview.serve(path, cleanup, valid)
		if err != nil {
			cleanup()
			return err
		}
		if err = sysopen.Open(u); err != nil {
			x.agentPreview.close()
		}
		return err
	}
	var cmd *exec.Cmd
	if t.OS == "darwin" {
		cmd = exec.Command("open", "-W", path)
	} else {
		cmd = exec.Command(path)
		cmd.Dir = filepath.Dir(path)
	}
	if err = cmd.Start(); err != nil {
		cleanup()
		return err
	}
	go func() { _ = cmd.Wait(); cleanup() }()
	return nil
}
func (x *exporter) Run(out, target string) error {
	path, err := export.Launchable(x.p, target, out)
	if err != nil {
		return err
	}
	t, _ := export.ParseTarget(target)
	switch {
	case t.Web():
		u, err := x.preview.serve(path, nil, nil)
		if err != nil {
			return err
		}
		return sysopen.Open(u)
	case t.OS == "darwin":
		return exec.Command("open", path).Start()
	}
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	return cmd.Start()
}

package shell

import (
	"crypto/sha256"

	"path"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/document"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/panels/scripteditor"
	"go.akarpov.ru/aego/editor/panels/watch"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/project/diagnostics/summary"
	"go.akarpov.ru/aego/project/scenario"
	"go.akarpov.ru/aego/ui/widgets"
)

func (a *App) saveMetadata(name string, before [32]byte, data []byte, current func() bool) (func(), error) {
	pl := a.ctx.Pipeline
	if pl == nil {
		return nil, nil
	}
	batch, err := pl.SaveAudioMetadata(name, before, data, func() bool { return a.ctx.Pipeline == pl && current() })
	if err != nil || batch == nil {
		return nil, err
	}
	return func() { a.ctx.ApplyBatch(batch); a.reportSavedImport(batch, nil) }, nil
}

func (a *App) attachCode() {
	// Save, Autosave and Save All must also refresh imported assets without a file watcher.
	a.ctx.Docs.Subscribe(func(ev document.Event) {
		if ev.Imported || a.ctx.Pipeline == nil {
			return
		}
		if ev.Kind == document.EvSaved {
			if d := a.ctx.Docs.Get(ev.Doc); d != nil && d.Path != "" {
				a.importSavedSource(d.Path)
			}
			return
		}
		if ev.Kind != document.EvSourceSaved {
			return
		}
		if source, metadata := strings.CutSuffix(ev.Path, ".meta"); metadata {
			if id, ok := a.ctx.Pipeline.Lookup(source); ok {
				batch, err := a.ctx.Pipeline.ReloadMetadata(id)
				a.ctx.ApplyBatch(batch)
				a.reportSavedImport(batch, err)
			}
			return
		}
		if strings.EqualFold(path.Ext(ev.Path), ".aes") {
			a.importSavedSource(ev.Path)
			return
		}
		id, ok := a.ctx.Pipeline.Lookup(ev.Path)
		if !ok {
			return
		}
		switch strings.ToLower(path.Ext(ev.Path)) {
		case ".aeshader", ".glsl", ".aemat", ".aeart", ".aepreset":
		default:
			return
		}
		var batch *pipeline.Batch
		var err error
		if strings.EqualFold(path.Ext(ev.Path), ".aeart") {
			// Linked PNGs depend on the saved art source even without a file watcher. Publish them only after the art import succeeds.
			batch, err = a.ctx.Pipeline.ReimportWithDependents(id)
		} else {
			batch, err = a.ctx.Pipeline.Reimport(id)
		}
		a.ctx.ApplyBatch(batch)
		a.reportSavedImport(batch, err)
	})
	a.consolePanel.Navigation = a.ctx
	if a.opt.Code == nil {
		return
	}
	e := a.eng
	a.ctx.Code = a.opt.Code
	a.consolePanel.ScriptStop = a.opt.Code.ScriptStop
	a.problemsPanel.ScriptStop = a.opt.Code.ScriptStop
	a.crashesPanel.OpenLocal = a.opt.Code.ReviewDiagnostic
	var runTests func(context.TestRequest) error
	if a.opt.RunTests != nil {
		runTests = a.runTests
	}
	var keys settings.ScriptKeys
	var lookup pipeline.PrefabCall
	if a.opt.Modules != nil {
		for _, v := range a.opt.Modules.Provided(pipeline.PrefabCallKind) {
			if k, ok := v.Value.(pipeline.PrefabCall); ok {
				lookup = k
				break
			}
		}
		for _, v := range a.opt.Modules.Provided(settings.ScriptKeysKind) {
			if k, ok := v.Value.(settings.ScriptKeys); ok {
				keys = k
				break
			}
		}
	}
	root := a.opt.Project.Root
	a.opt.Code.Attach(scripteditor.Deps{
		Recordings: func(id string, fixture [32]byte) ([]scenario.SavedRecording, error) {
			return summary.ScenarioRecordings(root, engine.Version, id, fixture)
		},
		SettingKeys:     keys,
		DefaultsPreview: a.settings.DefaultsPreview,
		PrefabCall:      lookup,
		PinWatch: func(expr string) {
			a.watchPanel.PinFrame(expr)
			a.ws.Show(watch.ID)
		},
		Settings:   a.opt.Settings,
		AssetUsers: a.ctx.FindAssetUses,
		AssetID: func(name string) ids.AssetID {
			if pl := a.ctx.Pipeline; pl != nil {
				id, _ := pl.Lookup(name)
				return id
			}
			return ids.AssetID{}
		},
		ShowDependencies: func(id ids.AssetID, filter string) {
			a.refsPanel.ShowMatchingDependencies(id, filter)
			a.ws.Focus(a.refsPanel.ID())
		},
		ExportHint:      a.buildInfo,
		ShowExportAsset: a.showExportAsset,
		PrefabID: func(name string) ids.AssetID {
			if pl := a.ctx.Pipeline; pl != nil {
				if id, ok := pl.Lookup(name); ok {
					if e, ok := pl.Entry(id); ok && !e.Missing && e.Kind == asset.ArtPrefab && e.Source == name {
						return id
					}
				}
			}
			return ids.AssetID{}
		},
		AssetPath: func(id ids.AssetID) string {
			if a.ctx.Pipeline == nil {
				return ""
			}
			rel, _ := a.ctx.Pipeline.PathOf(id)
			return rel
		},
		ShowSetting:     func(id string) { a.ctx.Open(context.SettingAt(id)) },
		Tapes:           a.play,
		PlayRange:       a.play.TestRange,
		CreateTest:      a.play.CreateTest,
		InspectScenario: a.opt.InspectScenario,
		RunTests:        runTests,
		StopDebugTest:   a.opt.StopDebugTest,
		Tests:           &a.testRun,
		ScenarioCalls:   a.profiler.ScenarioCalls,
		ShowCalls: func(file string, line int) {
			a.profiler.FocusCalls(file, line)
		},
		Docs:      a.ctx,
		Selection: a.ctx,
		Commands:  a.ctx.Commands,
		Notices:   a.ctx,
		Nav:       a.ctx,
		Problems:  a.ctx,
		Scripts:   a.ctx.Scripts,
		Viewport:  a.viewport,
		Now:       e.Platform().Now,
		Submit:    func(fn func()) { e.Jobs().Submit(fn) },
		OnMain:    func(fn func()) { e.Jobs().OnMain(fn) },
		Presence:  a.presence,
	}, a.ws)
	a.ctx.OpenScript = a.opt.Code.Open
}

func (a *App) importSavedSource(rel string) {
	pl := a.ctx.Pipeline
	id, ok := pl.Lookup(rel)
	if !ok {
		added, removed, err := pl.Scan()
		if err != nil {
			a.reportSavedImport(nil, err)
			return
		}
		batch, err := pl.Import(added...)
		if batch != nil {
			batch.Removed = append(batch.Removed, removed...)
		}
		a.ctx.ApplyBatch(batch)
		a.reportSavedImport(batch, err)
		return
	}
	batch, err := pl.Import(id)
	a.ctx.ApplyBatch(batch)
	a.reportSavedImport(batch, err)
}

// Save publishes bytes before importing. Do not silently describe the result as current when the pipeline asks to retry or reports failed subassets.
func (a *App) reportSavedImport(batch *pipeline.Batch, err error) {
	if batch != nil && len(batch.Retry) != 0 {
		a.ctx.Notify(context.LevelWarn, i18n.Note("editor.shell.saved_import_retry", "Saved source has {count} pending imports; reimport the asset after the source settles.", i18n.Str("count", strconv.Itoa(len(batch.Retry)))))
	}
	if err != nil {
		a.ctx.Notify(context.LevelError, err.Error())
	} else if batch == nil {
		a.ctx.Notify(context.LevelError, i18n.Tr("editor.shell.saved_import_missing", "Saved source did not produce an import result."))
	} else if len(batch.Failed) != 0 {
		a.ctx.Notify(context.LevelError, i18n.Note("editor.shell.saved_import_failed", "Saved source has {count} failed imports; see the import diagnostics.", i18n.Str("count", strconv.Itoa(len(batch.Failed)))))
	}
}

func (a *App) drawScriptsBanner(body mathx.Rect) {
	if a.play.State() == play.Stopped || a.ctx.Scripts == nil {
		return
	}
	gen, failed := a.ctx.Scripts.Status()
	if !failed {
		return
	}
	ui := a.ui
	th := &ui.Theme
	msg := i18n.Tr("editor.shell.running_script_build_formatuint_the", "Running script build {formatuint}, the latest source failed to compile", i18n.Str("formatuint", strconv.FormatUint(gen, 10)))
	h := th.RowHeight + 8
	w := min(body.W-16, ui.TextSize(msg).X+2*th.Padding+100)
	r := mathx.Rect{X: body.X + (body.W-w)/2, Y: body.Y + 6, W: w, H: h}
	ui.Rect(r, th.PanelAlt)
	ui.Outline(r, th.Warn)
	ui.PushClip(r)
	ui.Text(msg, mathx.Vec2{X: r.X + th.Padding, Y: ui.TextY(r)}, th.Warn)
	ui.PopClip()
	br := mathx.Rect{X: r.X + r.W - 90, Y: r.Y + 4, W: 84, H: h - 8}
	if widgets.ButtonRect(ui, ui.ID("scripts.problems"), br, i18n.Tr("editor.shell.problems", "Problems")) && a.ctx.ShowProblems != nil {
		a.ctx.ShowProblems("")
	}
}

func (a *App) sourceMatches(file string, hash [32]byte) bool {
	if doc := a.ctx.Docs.Script(file); doc != nil {
		return sha256.Sum256(doc.Code.Bytes()) == hash
	}
	src, err := a.ctx.Docs.ReadSource(file)
	return err == nil && sha256.Sum256(src) == hash
}

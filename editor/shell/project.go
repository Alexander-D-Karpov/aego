package shell

import (
	"errors"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/editor/core/play"
	"go.akarpov.ru/aego/editor/core/sysopen"
	"go.akarpov.ru/aego/editor/core/workspace"
	"go.akarpov.ru/aego/editor/shell/launcher"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/remoteexample"
)

const (
	CommandNewProject   = "file.new_project"
	CommandOpenProject  = "file.open_project"
	CommandRecentPrefix = "file.recent."
	CommandCloseProject = "file.close_project"
	CommandRunTests     = "play.run_tests"
	CommandOpenLogs     = "help.open_logs"
	CommandCrashReports = "help.crash_reports"
	CommandReportBug    = "help.report_bug"
	CommandInstallGo    = "help.install_go"
	recentCommands      = 5
	issuesURL           = "https://git.akarpov.ru/sanspie/aego/issues/new"
	repositoryURL       = "https://git.akarpov.ru/sanspie/aego"
	developerURL        = "https://about.akarpov.ru"
	telegramURL         = "https://t.me/sanspie"
	goDownloadURL       = "https://go.dev/dl/"
	tabRecent           = "recent"
	tabNew              = "new"
)

var errNoRelaunch = errors.New("switching projects is not available in this editor")

func (a *App) registerProject() error {
	canSwitch := func() bool { return a.opt.Relaunch != nil }
	list := []command.Desc{
		{ID: CommandNewProject, Name: "New Project…", Category: "File", Order: 50, Enabled: canSwitch,
			Run: func() error { return a.switchTo("", tabNew) }},
		{ID: CommandOpenProject, Name: "Open Project…", Category: "File", Order: 60, Enabled: canSwitch, Run: a.openProject},
		{ID: CommandCloseProject, Name: "Close Project", Category: "File", Order: 890, Enabled: canSwitch,
			Run: func() error { return a.switchTo("", tabRecent) }},
		{ID: CommandOpenLogs, Name: "Open Logs Folder", Category: "Help", Order: 200,
			Enabled: func() bool { return a.opt.LogsDir != "" },
			Run:     func() error { return sysopen.Open(a.opt.LogsDir) }},
		{ID: CommandCrashReports, Name: "Crash Reports", Category: "Help", Order: 210,
			Run: func() error {
				a.ws.Show(a.crashesPanel.ID())
				return nil
			}},
		{ID: CommandReportBug, Name: "Report a Bug…", Category: "Help", Order: 220,
			Run: func() error { return sysopen.Open(a.bugURL()) }},
	}
	for i := 0; i < recentCommands; i++ {
		name := "Open Recent " + strconv.Itoa(i+1)
		n := i + 1
		list = append(list, command.Desc{
			ID: CommandRecentPrefix + strconv.Itoa(i+1), Name: name, Category: "File", Order: 70 + i,
			Label: func() string {
				a.recentList()
				if i < len(a.recentLabels) {
					return a.recentLabels[i]
				}
				return i18n.Tr("editor.shell.open_recent_n", "Open Recent {n}", i18n.Int("n", int64(n)))
			},
			Enabled: func() bool {
				_, ok := a.recentAt(i)
				return ok && canSwitch()
			},
			Run: func() error {
				if e, ok := a.recentAt(i); ok {
					return a.switchTo(e.Path, "")
				}
				return nil
			},
		})
	}
	if a.opt.RunTests != nil {
		list = append(list, command.Desc{ID: CommandRunTests, Name: "Run Script Tests", Category: "Play", Order: 400,
			Enabled: func() bool { return !a.testRun.Running }, Run: func() error { return a.runTests(context.TestRequest{Seed: 1}) }})
	}
	if a.opt.NativeNote != "" {
		list = append(list, command.Desc{ID: CommandInstallGo, Name: "Install Go…", Category: "Help", Order: 230,
			Run: func() error { return sysopen.Open(goDownloadURL) }})
	}
	for _, d := range list {
		if err := a.ctx.Commands.Register(d); err != nil {
			return err
		}
	}
	return nil
}

func recentName(e launcher.Entry) string {
	if e.Name != "" {
		return e.Name
	}
	return filepath.Base(e.Path)
}

// Include the path when names collide, both in the menu and command search.
func recentNames(list []launcher.Entry) []string {
	counts := make(map[string]int, len(list))
	for _, e := range list {
		counts[recentName(e)]++
	}
	names := make([]string, len(list))
	for i, e := range list {
		names[i] = recentName(e)
		if counts[names[i]] > 1 {
			names[i] += " — " + e.Path
		}
	}
	return names
}

func (a *App) recentList() []launcher.Entry {
	if a.opt.Recent == "" {
		return nil
	}
	now := a.eng.Platform().Now()
	if a.recentLoaded && now < a.recentNext {
		return a.recent
	}
	list, _ := launcher.LoadRecent(a.opt.Recent)
	out := list[:0]
	for _, e := range list {
		if !e.Missing && e.Path != a.opt.Project.Root {
			out = append(out, e)
		}
	}
	a.recent, a.recentNext, a.recentLoaded = out, now+2, true
	a.recentLabels = a.recentLabels[:0]
	for _, name := range recentNames(out) {
		a.recentLabels = append(a.recentLabels, i18n.Tr("editor.shell.open_recent_item", "Open {name}", i18n.Str("name", name)))
	}
	return a.recent
}

func (a *App) recentAt(i int) (launcher.Entry, bool) {
	list := a.recentList()
	if i < 0 || i >= len(list) {
		return launcher.Entry{}, false
	}
	return list[i], true
}

func (a *App) leave(target, tab string) {
	if err := a.opt.Relaunch(target, tab); err != nil {
		a.ctx.Notify(context.LevelError, i18n.Note("editor.shell.cannot_start_the_editor_again", "cannot start the editor again: {error}", i18n.Str("error", err.Error())))
		return
	}
	a.quitting = true
	a.eng.Quit()
}

func (a *App) switchTo(target, tab string) error {
	if a.opt.Relaunch == nil {
		return errNoRelaunch
	}
	if !a.ctx.Docs.Dirty() {
		a.leave(target, tab)
		return nil
	}
	a.ctx.Ask(context.Question{
		Title:   i18n.Tr("editor.shell.unsaved_changes", "Unsaved changes"),
		Message: i18n.Tr("editor.shell.save_the_changed_scenes_and", "Save the changed scenes and scripts before leaving this project?"),
		Buttons: []string{i18n.Tr("editor.shell.save_and_continue", "Save and Continue"), i18n.Tr("editor.shell.discard", "Discard"), i18n.Tr("editor.shell.cancel", "Cancel")},
		Then: func(choice int) {
			switch choice {
			case 0:
				if err := a.saveAll(); err != nil {
					a.ctx.Notify(context.LevelError, err.Error())
					return
				}
				a.leave(target, tab)
			case 1:
				a.leave(target, tab)
			}
		},
	})
	return nil
}

func (a *App) openProject() error {
	open := func(path string) {
		root, ok := launcher.ProjectRoot(strings.TrimSpace(path))
		if !ok {
			a.ctx.Notify(context.LevelError, i18n.Note("editor.shell.no_filename_in_path", "No {filename} in {path}", i18n.Str("filename", project.FileName), i18n.Str("path", path)))
			return
		}
		if err := a.switchTo(root, ""); err != nil {
			a.ctx.Notify(context.LevelError, err.Error())
		}
	}
	if pick := sysopen.Picker(a.eng.Window(), platform.DialogFolder, "", ""); pick != nil {
		pick(filepath.Dir(a.opt.Project.Root), open)
		return nil
	}
	a.ctx.Ask(context.Question{
		Title:   i18n.Tr("editor.shell.open_project", "Open project"),
		Fields:  []string{i18n.Tr("editor.shell.folder", "Folder")},
		Values:  []string{filepath.Dir(a.opt.Project.Root)},
		Buttons: []string{i18n.Tr("editor.shell.open", "Open"), i18n.Tr("editor.shell.cancel", "Cancel")},
		Submit:  func(v []string) { open(v[0]) },
	})
	return nil
}

func hasExampleScheme(raw string) bool {
	raw = strings.TrimSpace(raw)
	return len(raw) >= len("aego:") && strings.EqualFold(raw[:len("aego:")], "aego:")
}

// SDL on macOS delivers URL events as dropped files.
func (a *App) dropExampleLink() bool {
	found := false
	for _, raw := range a.drops {
		found = found || hasExampleScheme(raw)
	}
	if !found {
		return false
	}
	if len(a.drops) != 1 {
		a.ctx.Notify(context.LevelError, i18n.Tr("editor.shell.example_link_single", "Open an example link separately from other dropped items."))
		return true
	}
	raw := strings.TrimSpace(a.drops[0])
	if _, err := remoteexample.ParseLink(raw); err != nil {
		a.ctx.Notify(context.LevelError, err.Error())
		return true
	}
	if a.opt.OpenExampleLink == nil {
		a.ctx.Notify(context.LevelError, i18n.Tr("editor.shell.example_link_unavailable", "Opening example links is unavailable in this editor."))
		return true
	}
	if err := a.opt.OpenExampleLink(raw); err != nil {
		a.ctx.Notify(context.LevelError, i18n.Note("editor.shell.cannot_start_the_editor_again", "cannot start the editor again: {error}", i18n.Str("error", err.Error())))
	}
	return true
}

func (a *App) dropProject() bool {
	if len(a.drops) != 1 {
		return false
	}
	root, ok := launcher.ProjectRoot(a.drops[0])
	if !ok {
		return false
	}
	if root != a.opt.Project.Root {
		if err := a.switchTo(root, ""); err != nil {
			a.ctx.Notify(context.LevelError, err.Error())
		}
	}
	return true
}

func (a *App) pickFolder(start string, done func(string)) {
	if pick := sysopen.Picker(a.eng.Window(), platform.DialogFolder, "", ""); pick != nil {
		pick(start, done)
	}
}

func (a *App) importAssetFile(dir string) {
	project, pipeline := a.ctx.Project, a.ctx.Pipeline
	apply := func(file string) {
		if a.ctx.Project != project || a.ctx.Pipeline != pipeline {
			a.ctx.Notify(context.LevelError, i18n.Tr("editor.assets.import_project_changed", "The project changed before import completed."))
			return
		}
		if file != "" {
			a.assetsPanel.ImportFiles([]string{file}, dir)
		}
	}
	if win := a.eng.Window(); win != nil {
		if picker, ok := win.(platform.FileDialogs); ok {
			err := picker.ShowFileDialog(platform.FileDialog{Kind: platform.DialogOpenFile, Start: a.opt.Project.Root}, func(file string, ok bool) {
				if ok {
					apply(file)
				}
			})
			if err == nil {
				return
			}
		}
	}
	a.ctx.Ask(context.Question{
		Title:   i18n.Tr("editor.assets.import_file", "Import File…"),
		Fields:  []string{i18n.Tr("editor.assets.external_file_path", "File path")},
		Buttons: []string{i18n.Tr("editor.art.import_action", "Import"), i18n.Tr("editor.art.cancel", "Cancel")},
		Submit: func(values []string) {
			if len(values) > 0 {
				apply(strings.TrimSpace(values[0]))
			}
		},
	})
}

func (a *App) bugURL() string {
	body := "Aego " + engine.Version + ", " + runtime.GOOS + "/" + runtime.GOARCH + ", GPU: " + a.eng.Caps().Renderer +
		"\n\nWhat happened:\n\nWhat you expected:\n\nSteps to reproduce:\n\nThe editor log is in Help → Open Logs Folder.\n"
	return issuesURL + "?body=" + url.QueryEscape(body)
}

func (a *App) openSupportURL(target string) {
	if err := sysopen.Open(target); err != nil {
		a.ctx.Notify(context.LevelError, err.Error())
	}
}

func (a *App) runTests(req context.TestRequest) error {
	if req.Debug && (a.play.State() != play.Stopped || a.opt.StopDebugTest == nil || req.Profile || req.Render || !context.IsScenario(req.File)) {
		return errors.New("debug scenario unavailable")
	}
	if a.testRun.Running || a.opt.RunTests == nil {
		return errors.New("test runner unavailable")
	}
	if a.profiler != nil {
		a.profiler.SetScenario("", nil)
	}
	a.testRun = context.TestRun{Request: req, Running: true}
	a.testRevision++
	a.testsCurrent = a.captureTestInputs(req)
	a.ctx.Notify(context.LevelInfo, i18n.Note("editor.shell.running_script_tests", "Running script tests…"))
	a.opt.RunTests(req, a.testsDone)
	return nil
}

func (a *App) testsDone(run context.TestRun) {
	run.Stale = run.Stale || !a.TestInputsCurrent()
	if run.Stale {
		a.testsCurrent = nil
		run.Calls = nil
	}
	a.testRun = run
	a.testRevision++
	if run.Cancelled {
		a.ctx.Notify(context.LevelInfo, i18n.Note("editor.shell.scenario_stopped", "Scenario stopped"))
		return
	}
	for line := range strings.Lines(run.Output) {
		if msg := strings.TrimSpace(line); msg != "" {
			a.scriptLog.Info(msg)
		}
	}
	a.ws.Show(workspace.Console)
	if run.Stale {
		a.ctx.Notify(context.LevelWarn, i18n.Note("editor.shell.tests_changed", "Scripts changed during the run. Run the tests again."))
		return
	}
	for _, d := range run.Diagnostics {
		fields := []log.Field{log.F("file", d.Path), log.F("line", d.Line), log.F("column", d.Col), log.F("code", d.Code)}
		if d.Error {
			a.scriptLog.Error(d.Code+" · "+d.Message, fields...)
		} else {
			a.scriptLog.Warn(d.Code+" · "+d.Message, fields...)
		}
	}
	failed := run.Error != "" || len(run.Cases) == 0
	if run.Error != "" {
		a.scriptLog.Error(run.Error)
	}
	for _, item := range run.Cases {
		var fields []log.Field
		if item.Target != "" {
			fields = []log.Field{log.F("file", item.Target), log.F("line", item.TargetLine)}
		}
		if item.Failure != "" {
			if item.Code != "" {
				fields = append(fields, log.F("code", item.Code))
			}
			failed = true
			a.scriptLog.Error("FAIL "+item.Name+" · "+item.Failure, fields...)
		} else {
			a.scriptLog.Info("PASS "+item.Name, fields...)
		}
	}
	if run.Calls != nil && a.profiler != nil && len(run.Cases) == 1 {
		a.profiler.SetScenario(run.Cases[0].Name, run.Calls)
		if !failed {
			a.ws.Show(workspace.Profiler)
		}
	}
	if failed {
		a.ctx.Notify(context.LevelError, i18n.Note("editor.shell.script_tests_failed_see_console", "Script tests failed, see Console and Problems"))
		return
	}
	a.ctx.Notify(context.LevelInfo, i18n.Note("editor.shell.script_tests_passed", "Script tests passed"))
}

func (a *App) nativeHint() string {
	if a.opt.NativeNote == "" {
		return ""
	}
	return i18n.Tr("editor.shell.go_not_found_native_code", "Go not found — native code is not built (Help → Install Go)")
}

func (a *App) OpenAgentProject(root string) {
	if err := a.switchTo(root, ""); err != nil {
		a.ctx.Notify(context.LevelWarn, err.Error())
	}
}

package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
)

func exportUsage() string {
	return i18n.Tr("cli.export.usage", `usage: aego export [dir] [flags]

  --target host|linux|windows|darwin[/amd64|/arm64]|web   default host
  --debug | --development | --release                 default development
  --server | --mobile   check dependencies and resources with --check
  --out dir        output directory, default <project>/exports/<os>-<arch>-<profile>
  --cc compiler    C compiler for a cross target, or CC_<OS>_<ARCH>
  --check          run the pre-export checks only
  --json           print the report as JSON
  --trim-prefabs   omit unreferenced prefabs outside declared folders
  --prefab-folders folders for dynamic lookups, separated by commas
  --split-levels   write separate Release packages for levels
  --single-package write one Release package with an update catalog
  --preset name    use a project build preset by name or ID
  --start-muted    start the web player with audio off
  --compare file   compare with a previous JSON build report
  --engine dir     path to the aego source tree
  --release-json   pack the export and write the signed release.json its copies update from
  --channel c      update channel of that release: stable or nightly
  --base-url url   where the archive is downloaded from, update.url/<channel> by default
  --key-file file  private key that signs release.json, from aego release keygen`)
}

func cmdExport(args []string) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	trim := fs.Bool("trim-prefabs", false, i18n.Tr("cli.export.flag.trim_prefabs", "omit unreferenced prefabs outside declared folders"))
	folders := fs.String("prefab-folders", "", i18n.Tr("cli.export.flag.prefab_folders", "folders for dynamic lookups, separated by commas"))
	single := fs.Bool("single-package", false, i18n.Tr("cli.export.flag.single", "write one release package with an update catalog"))
	split := fs.Bool("split-levels", false, i18n.Tr("cli.export.flag.split", "write separate release packages for levels"))
	preset := fs.String("preset", "", i18n.Tr("cli.export.flag.preset", "project build preset name or ID"))
	muted := fs.Bool("start-muted", false, i18n.Tr("cli.export.flag.start_muted", "start the web player with audio off"))
	compare := fs.String("compare", "", i18n.Tr("cli.export.flag.compare", "previous JSON build report"))
	target := fs.String("target", "host", i18n.Tr("cli.export.flag.target", "target platform"))
	release := fs.Bool("release", false, i18n.Tr("cli.export.flag.release", "release profile"))
	server := fs.Bool("server", false, i18n.Tr("cli.export.flag.server", "check headless dependencies"))
	mobile := fs.Bool("mobile", false, i18n.Tr("cli.export.flag.mobile", "check mobile resources and controls"))
	debugBuild := fs.Bool("debug", false, i18n.Tr("cli.export.flag.debug", "include script step maps"))
	development := fs.Bool("development", false, i18n.Tr("cli.export.flag.development", "development profile"))
	out := fs.String("out", "", i18n.Tr("cli.export.flag.out", "output directory"))
	cc := fs.String("cc", "", i18n.Tr("cli.export.flag.cc", "C compiler for the target"))
	check := fs.Bool("check", false, i18n.Tr("cli.export.flag.check", "run the pre-export checks only"))
	asJSON := fs.Bool("json", false, i18n.Tr("cli.export.flag.json", "print the report as JSON"))
	engineDir := fs.String("engine", "", i18n.Tr("cli.export.flag.engine", "path to the aego source tree"))
	releaseJSON := fs.Bool("release-json", false, i18n.Tr("cli.export.flag.release_json", "pack the export and write the signed release.json its copies update from"))
	channel := fs.String("channel", "stable", i18n.Tr("cli.export.flag.channel", "update channel of the release: stable or nightly"))
	baseURL := fs.String("base-url", "", i18n.Tr("cli.export.flag.base_url", "where the archive is downloaded from; update.url/<channel> by default"))
	keyFile := fs.String("key-file", "", i18n.Tr("cli.export.flag.key_file", "private key that signs release.json"))
	dir, rest := firstArg(args)
	if err := fs.Parse(rest); err != nil {
		fmt.Fprintln(os.Stderr, exportUsage())
		return 2
	}
	profile := bundle.Development
	var selected bool
	for _, choice := range []struct {
		enabled bool
		mode    string
	}{
		{*development, bundle.Development},
		{*release, bundle.Release},
		{*debugBuild, bundle.Debug},
		{*server, project.BuildServer},
		{*mobile, project.BuildMobile},
	} {
		if !choice.enabled {
			continue
		}
		if selected {
			fmt.Fprintln(os.Stderr, "aego:", i18n.Tr("cli.export.profiles", "choose one export profile"))
			return 2
		}
		profile, selected = choice.mode, true
	}
	checkRequired := func() bool {
		if !project.CheckOnlyProfile(profile) || *check {
			return false
		}
		fmt.Fprintln(os.Stderr, "aego:", i18n.Tr("cli.export.check_required", "Server and Mobile require --check. These profiles cannot build an application."))
		return true
	}
	if checkRequired() {
		return 2
	}
	if *single && *split || fs.NArg() != 0 || *check && (*releaseJSON || *compare != "") || *releaseJSON && (*debugBuild || *development || *asJSON) {
		fmt.Fprintln(os.Stderr, exportUsage())
		return 2
	}
	p, err := openProject(dir)
	if err != nil {
		return fail(err)
	}
	var application project.BuildApplication
	var presetID string
	var stored bool
	var maxBytes int64
	if *preset != "" {
		b, ok := p.BuildPreset(*preset)
		if !ok {
			return fail(fmt.Errorf("unknown export preset %q", *preset))
		}
		var conflict string
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "target", "trim-prefabs", "prefab-folders", "split-levels", "single-package", "debug", "development", "release", "server", "mobile", "start-muted":
				conflict = f.Name
			}
		})
		if conflict != "" {
			return fail(fmt.Errorf("--preset cannot be combined with --%s", conflict))
		}
		*target, *release, *muted = b.Target, b.Mode == bundle.Release, b.StartMuted
		*trim, *folders = b.TrimPrefabs, b.PrefabFolders
		*split = b.Split
		*single = b.SinglePackage
		profile = b.Mode
		if checkRequired() {
			return 2
		}
		application = b.Application
		presetID, stored, maxBytes = b.ID, b.Stored, b.MaxBytes
		if *releaseJSON && !*release {
			return fail(fmt.Errorf("--release-json requires a release preset"))
		}
	}
	if *releaseJSON {
		t, err := export.ParseTarget(*target)
		if err != nil || t.Web() || (*channel != "stable" && *channel != "nightly") {
			fmt.Fprintln(os.Stderr, exportUsage())
			return 2
		}
		profile = bundle.Release
	}
	var before *export.Report
	if *compare != "" {
		var err error
		if before, err = export.ReadReport(*compare); err != nil {
			return fail(err)
		}
	}
	root := ""
	if !*check {
		if root, err = projects.EngineRoot(*engineDir); err != nil {
			return fail(err)
		}
	}
	var logw io.Writer
	if !*asJSON {
		logw = os.Stderr
	}
	rep, err := export.Export(export.Options{
		Application: application,
		TrimPrefabs: *trim, PrefabFolders: *folders, PresetID: presetID, Split: *split, SinglePackage: *single, Stored: stored, MaxBytes: maxBytes, StartMuted: *muted, Compare: before, Project: p, Engine: root, Target: *target, Profile: profile, Out: *out, CC: *cc, CheckOnly: *check, Log: logw,
	})
	if rep == nil {
		return fail(err)
	}
	if *asJSON {
		if jerr := rep.JSON(os.Stdout); jerr != nil {
			return fail(jerr)
		}
	} else {
		rep.Print(os.Stdout)
		if err != nil && !rep.Blocked {
			fmt.Fprintln(os.Stderr, "aego:", err)
		}
	}
	switch {
	case rep.Blocked:
		return 2
	case err != nil:
		return 1
	}
	if *check && !*asJSON {
		fmt.Println("export check: ok")
	}
	if *releaseJSON && !*check {
		if err := exportRelease(p, rep, *channel, *baseURL, *keyFile); err != nil {
			return fail(err)
		}
	}
	return 0
}

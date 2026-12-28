package main

import (
	"flag"
	"fmt"
	"go.akarpov.ru/aego/engine/i18n"
	"io"
	"os"

	"go.akarpov.ru/aego/app/export"
	"go.akarpov.ru/aego/app/projects"
	"go.akarpov.ru/aego/runtime/bundle"
)

func exportUsage() string {
	return i18n.Tr("cli.export.usage", `usage: aego export [dir] [flags]

  --target host|linux|windows|darwin[/amd64|/arm64]|web   default host
  --debug | --development | --release                 default development
  --out dir        output directory, default <project>/exports/<os>-<arch>-<profile>
  --cc compiler    C compiler for a cross target, or CC_<OS>_<ARCH>
  --check          run the pre-export checks only
  --json           print the report as JSON
  --trim-prefabs   omit unreferenced prefabs outside declared folders
  --prefab-folders folders for dynamic lookups, separated by commas
  --split-levels   write separate Release packages for levels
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
	split := fs.Bool("split-levels", false, i18n.Tr("cli.export.flag.split", "write separate release packages for levels"))
	preset := fs.String("preset", "", i18n.Tr("cli.export.flag.preset", "project build preset name or ID"))
	muted := fs.Bool("start-muted", false, i18n.Tr("cli.export.flag.start_muted", "start the web player with audio off"))
	compare := fs.String("compare", "", i18n.Tr("cli.export.flag.compare", "previous JSON build report"))
	target := fs.String("target", "host", i18n.Tr("cli.export.flag.target", "target platform"))
	release := fs.Bool("release", false, i18n.Tr("cli.export.flag.release", "release profile"))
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
	if *release && *development || *debugBuild && (*release || *development) {
		fmt.Fprintln(os.Stderr, "aego:", i18n.Tr("cli.export.profiles", "choose only one of --debug, --release and --development"))
		return 2
	}
	if fs.NArg() != 0 || *check && (*releaseJSON || *compare != "") || *releaseJSON && (*debugBuild || *development || *asJSON) {
		fmt.Fprintln(os.Stderr, exportUsage())
		return 2
	}
	p, err := openProject(dir)
	if err != nil {
		return fail(err)
	}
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
			case "target", "trim-prefabs", "prefab-folders", "split-levels", "debug", "development", "release", "start-muted":
				conflict = f.Name
			}
		})
		if conflict != "" {
			return fail(fmt.Errorf("--preset cannot be combined with --%s", conflict))
		}
		*target, *release, *muted = b.Target, b.Mode == bundle.Release, b.StartMuted
		*trim, *folders = b.TrimPrefabs, b.PrefabFolders
		*split = b.Split
		*debugBuild = b.Mode == bundle.Debug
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
		*release = true
	}
	var before *export.Report
	if *compare != "" {
		var err error
		if before, err = export.ReadReport(*compare); err != nil {
			return fail(err)
		}
	}
	profile := bundle.Development
	if *debugBuild {
		profile = bundle.Debug
	}
	if *release {
		profile = bundle.Release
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
		TrimPrefabs: *trim, PrefabFolders: *folders, PresetID: presetID, Split: *split, Stored: stored, MaxBytes: maxBytes, StartMuted: *muted, Compare: before, Project: p, Engine: root, Target: *target, Profile: profile, Out: *out, CC: *cc, CheckOnly: *check, Log: logw,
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

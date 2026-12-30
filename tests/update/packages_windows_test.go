//go:build aego_update && aego_export_smoke && windows && amd64

package update

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	upd "go.akarpov.ru/aego/update"
)

type windowsPackage struct{ cli, portable, setup, interrupted string }

func packageScript(t *testing.T, root string, args ...string) string {
	t.Helper()
	return buildCommand(t, root, "pwsh", append([]string{"-NoProfile", "-NonInteractive", "-File", filepath.Join(root, "tests", "update", "windows-package.ps1")}, args...)...)
}

func (k *kit) packWindows(src, version string) windowsPackage {
	t := k.t
	dir := t.TempDir()
	cli, _ := k.desktopBuild(src, version, dir)
	readme, err := os.ReadFile(filepath.Join(src, "tools", "release", "README.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"README.txt": readme, "VERSION": []byte(version + "\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	base := filepath.Join(k.web, "Aego-"+version)
	packageFile := windowsPackage{cli, base + ".zip", base + ".exe", ""}
	archive := exec.CommandContext(t.Context(), "pwsh", "-NoProfile", "-NonInteractive", "-Command",
		`Compress-Archive -LiteralPath aego.exe,aego-editor.exe,README.txt,VERSION -DestinationPath $env:AEGO_CI_ZIP -ErrorAction Stop`)
	archive.Dir = dir
	archive.Env = append(os.Environ(), "AEGO_CI_ZIP="+packageFile.portable)
	if out, err := archive.CombinedOutput(); err != nil {
		t.Fatalf("portable ZIP: %v\n%s", err, out)
	}
	compile := func(path string, flags ...string) {
		args := []string{"-V2", "-DVERSION=" + version, "-DSRC=" + dir, "-DOUT=" + path}
		args = append(args, flags...)
		buildCommand(t, src, "makensis.exe", append(args, filepath.Join(src, "tools", "release", "windows", "aego.nsi"))...)
	}
	compile(packageFile.setup)
	if version != oldVersion {
		packageFile.interrupted = base + "-interrupted.exe"
		compile(packageFile.interrupted, "-DAEGO_INSTALLER_TEST_INTERRUPT")
	}
	k.describe(packageFile.portable, upd.KindZip)
	k.describe(packageFile.setup, upd.KindInstaller)
	return packageFile
}

func expandWindows(t *testing.T, archive string) string {
	t.Helper()
	z, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	dir := t.TempDir()
	if err := os.CopyFS(dir, z); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (d *desktopProfile) windowsLaunch(dir, version string) {
	t := d.kit.t
	t.Helper()
	if d.kit.version(filepath.Join(dir, "aego.exe"), d.env()...) != "aego "+version {
		t.Fatal("wrong CLI version")
	}
	d.launch(filepath.Join(dir, "aego-editor.exe"))
}

func TestWindowsPackages(t *testing.T) {
	k, src, root := desktopKit(t)
	before := packageScript(t, root, "Before")
	if !strings.Contains(before, "isolated account checked") {
		t.Fatal(before)
	}
	old := k.packWindows(src, oldVersion)
	next := k.packWindows(root, nextVersion)
	portable := k.fetchUpdate(next.portable, upd.KindZip)
	setup := k.fetchUpdate(next.setup, upd.KindInstaller)
	for _, file := range []string{old.setup, next.setup, old.cli, next.cli} {
		t.Log(packageScript(t, root, "Signature", file))
	}
	for _, profile := range []string{"clean-profile", "existing-profile"} {
		mark := func(kind, action string) { t.Logf("install windows-amd64/%s/%s/%s checked", kind, profile, action) }
		d := k.profile(old.cli, profile == "existing-profile")
		first := expandWindows(t, old.portable)
		d.windowsLaunch(first, oldVersion)
		if _, err := upd.Detect(filepath.Join(first, "aego.exe")); err != upd.ErrNoInstall {
			t.Fatal("portable misidentified", err)
		}
		mark("zip", "first")
		d.windowsLaunch(expandWindows(t, portable), nextVersion)
		mark("zip", "upgrade")
		d.windowsLaunch(expandWindows(t, portable), nextVersion)
		mark("zip", "repeat")
		d.windowsLaunch(first, oldVersion)
		mark("zip", "rollback")
		if packageScript(t, root, "Before") != before {
			t.Fatal("portable changed the account")
		}
		out := packageScript(t, root, "Setup", old.setup, setup, next.interrupted, profile)
		for _, action := range strings.Fields("path no-path duplicate equivalent variable unicode long locked registry denied cancel interrupted") {
			if strings.Count(out, "verified "+action+" done") != 1 {
				t.Fatal(action, out)
			}
			mark("setup", action)
		}
		dir := filepath.Join(os.Getenv("RUNNER_TEMP"), "Aego test "+profile)
		d.windowsLaunch(dir, oldVersion)
		mark("setup", "first")
		install, err := upd.Detect(filepath.Join(dir, "aego.exe"))
		if err != nil || install.Kind != upd.KindInstaller || !strings.EqualFold(install.Root, dir) {
			t.Fatal(install, err)
		}
		install.Keep = t.TempDir()
		apply := func(a upd.Applied, err error) {
			t.Helper()
			if err != nil || a.Exit == nil {
				t.Fatal("missing installer", err)
			}
			cmd := exec.CommandContext(t.Context(), a.Exit.Path, append(a.Exit.Args[1:], "/NORESTART")...)
			cmd.Dir = d.kit.home
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			packageScript(t, root, "Check", dir)
		}
		apply(install.Apply(setup, nextVersion))
		d.windowsLaunch(dir, nextVersion)
		mark("setup", "upgrade")
		apply(install.Restore())
		d.windowsLaunch(dir, oldVersion)
		mark("setup", "rollback")
		apply(install.Apply(setup, nextVersion))
		d.windowsLaunch(dir, nextVersion)
		mark("setup", "repeat")
		packageScript(t, root, "Remove", dir)
		if packageScript(t, root, "Before") != before {
			t.Fatal("uninstall left user changes")
		}
		mark("setup", "remove")
	}
}

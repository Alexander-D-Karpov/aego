//go:build aego_update && aego_export_smoke && darwin

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	upd "go.akarpov.ru/aego/update"
)

type macPackage struct{ cli, zip, dmg string }

func (k *kit) packMac(src, version string) macPackage {
	t := k.t
	dir := t.TempDir()
	cli, editor := k.desktopBuild(src, version, dir)
	prefix := filepath.Join(k.web, "Aego-"+version)
	buildCommand(t, src, "go", "run", "./tools/appbundle", "-bin", editor, "-out", dir, "-version", strings.Split(version, "-")[0], "-icon", "app/brand/png/aego-256.png")
	app := filepath.Join(dir, "Aego Editor.app")
	buildCommand(t, src, "ditto", "-c", "-k", "--sequesterRsrc", "--keepParent", app, prefix+".zip")
	buildCommand(t, src, "sh", "tools/release/dmg.sh", app, prefix+".dmg")
	buildCommand(t, dir, "hdiutil", "verify", prefix+".dmg")
	k.describe(prefix+".dmg", upd.KindApp)
	k.describe(prefix+".zip", upd.KindApp)
	return macPackage{cli, prefix + ".zip", prefix + ".dmg"}
}

func (m macPackage) install(t *testing.T, kind string) string {
	dir := t.TempDir()
	if kind == "zip" {
		buildCommand(t, dir, "ditto", "-x", "-k", m.zip, dir)
	} else {
		mount := t.TempDir()
		buildCommand(t, dir, "hdiutil", "attach", "-readonly", "-nobrowse", "-noautoopen", "-mountpoint", mount, m.dmg)
		defer buildCommand(t, dir, "hdiutil", "detach", mount)
		buildCommand(t, dir, "ditto", filepath.Join(mount, "Aego.app"), filepath.Join(dir, "Aego Editor.app"))
	}
	return filepath.Join(dir, "Aego Editor.app")
}

func macCheck(t *testing.T, app string) string {
	t.Helper()
	bin := filepath.Join(app, "Contents", "MacOS", "aego-editor")
	st, err := os.Stat(bin)
	if err != nil || st.Mode()&0111 == 0 {
		t.Fatal("missing executable", err)
	}
	arch := map[string]string{"amd64": "x86_64", "arm64": "arm64"}[runtime.GOARCH]
	buildCommand(t, app, "lipo", bin, "-verify_arch", arch)
	buildCommand(t, app, "codesign", "--verify", "--deep", "--strict", app)
	if info := buildCommand(t, app, "codesign", "-dv", "--verbose=4", app); !strings.Contains(info, "Signature=adhoc") {
		t.Fatal("expected ad hoc signature")
	}
	out, err := exec.CommandContext(t.Context(), "spctl", "--assess", "--type", "execute", "--verbose", app).CombinedOutput()
	if err != nil && !strings.Contains(string(out), "rejected") {
		t.Fatal("Gatekeeper assessment unavailable", err)
	}
	t.Logf("arch=%s signature=ad-hoc notarization=none Gatekeeper=%s", arch, strings.TrimSpace(string(out)))
	return bin
}

func TestMacPackages(t *testing.T) {
	k, base, root := desktopKit(t)
	old := k.packMac(base, oldVersion)
	next := k.packMac(root, nextVersion)
	download := k.fetchUpdate(next.zip, upd.KindApp)
	for _, format := range []string{"zip", "dmg"} {
		for _, profile := range []string{"clean-profile", "existing-profile"} {
			mark := func(phase string) {
				t.Logf("install macos-%s/%s/%s/%s checked", runtime.GOARCH, format, profile, phase)
			}
			d := k.profile(old.cli, profile == "existing-profile")
			oldApp := old.install(t, format)
			candidate := next.install(t, format)
			exe := macCheck(t, oldApp)
			d.launch(exe)
			d.launch(macCheck(t, candidate))
			hash := func(bin string) string {
				h, _, err := upd.Sum(bin)
				if err != nil {
					t.Fatal(err)
				}
				return h
			}
			prior, want := hash(exe), hash(filepath.Join(candidate, "Contents", "MacOS", "aego-editor"))
			if prior == want {
				t.Fatal("unchanged editor")
			}
			mark("first")
			install, err := upd.Detect(exe)
			if err != nil || install.Kind != upd.KindApp {
				t.Fatal(err)
			}
			if _, err := install.Apply(download, nextVersion); err != nil || !install.HasPrevious() || hash(exe) != want {
				t.Fatal("upgrade failed", err)
			}
			d.launch(macCheck(t, oldApp))
			mark("upgrade")
			if _, err := install.Restore(); err != nil || hash(exe) != prior {
				t.Fatal("rollback failed", err)
			}
			d.launch(macCheck(t, oldApp))
			mark("rollback")
			if _, err := install.Apply(download, nextVersion); err != nil || hash(exe) != want {
				t.Fatal("repeat failed", err)
			}
			d.launch(macCheck(t, oldApp))
			mark("repeat")
		}
	}
}

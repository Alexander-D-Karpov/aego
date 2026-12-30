//go:build aego_update && aego_export_smoke && amd64

package update

import (
	"archive/zip"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	upd "go.akarpov.ru/aego/update"
)

const oldRelease = "d836b002158c2c42e67cb468dbd0761e40d7735d"
const oldVersion = "0.15.1"
const nextVersion = "0.16.0-local"

type linuxPackage struct {
	cli, archive, image string
}

func buildCommand(t *testing.T, dir, program string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), program, args...)
	cmd.Dir = dir
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", program, err, b)
	}
	return strings.TrimSpace(string(b))
}

func previousSource(t *testing.T, root string) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "release.zip")
	buildCommand(t, root, "git", "archive", "--format=zip", "--output="+file, oldRelease)
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	src := filepath.Join(dir, "src")
	if err := os.CopyFS(src, z); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(src, ".cache/native/linux_amd64"), os.DirFS(filepath.Join(root, ".cache/native/linux_amd64"))); err != nil {
		t.Fatal(err)
	}
	return src
}

func (k *kit) packLinux(src, version, commit string) linuxPackage {
	t := k.t
	t.Helper()
	stage := "aego-" + version + "-linux-amd64"
	path := filepath.Join(k.web, stage)
	pkg := linuxPackage{filepath.Join(path, "bin/aego"), path + ".tar.gz", filepath.Join(k.web, "Aego-"+version+"-x86_64.AppImage")}
	for _, dir := range []string{"bin", "share"} {
		if err := os.MkdirAll(filepath.Join(path, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	flags := "-s -w -X go.akarpov.ru/aego/update.PublicKey=" + k.pub
	if version != oldVersion {
		flags += " -X go.akarpov.ru/aego/engine.Version=" + version
	}
	buildCommand(t, src, "go", "build", "-trimpath", "-buildvcs=false", "-ldflags", flags, "-o", pkg.cli, "./cmd/aego")
	if v := k.version(pkg.cli); v != "aego "+version {
		t.Fatal(v)
	}
	if deps := buildCommand(t, src, "ldd", pkg.cli); strings.Contains(deps, "not found") {
		t.Fatal(deps)
	}
	if err := os.WriteFile(filepath.Join(path, "VERSION"), []byte("v"+version+"\n"+commit+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	buildCommand(t, src, "cp", "tools/release/README.txt", path)
	buildCommand(t, src, "cp", "app/brand/png/aego-256.png", filepath.Join(path, "share/aego.png"))
	buildCommand(t, k.web, "tar", "-czf", pkg.archive, stage)
	buildCommand(t, src, "sh", "tools/release/appimage.sh", path, pkg.image)
	return pkg
}

func linuxKit(t *testing.T) (*kit, linuxPackage, linuxPackage) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("AEGO_PRIVATE_XVFB") != "1" {
		t.Fatal("run with tools/websmoke/private-xvfb.sh")
	}
	t.Setenv("APPIMAGE", "")
	t.Setenv("APPIMAGE_EXTRACT_AND_RUN", "1")
	t.Setenv("MESA_GL_VERSION_OVERRIDE", "3.3")
	t.Setenv("MESA_GLSL_VERSION_OVERRIDE", "330")
	pub, priv, err := upd.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	k := &kit{t: t, pub: pub, web: t.TempDir(), cache: t.TempDir(), config: t.TempDir(), home: t.TempDir(), prior: oldVersion}
	k.serve()
	old := k.packLinux(previousSource(t, root), oldVersion, oldRelease)
	next := k.packLinux(root, nextVersion, buildCommand(t, root, "git", "rev-parse", "HEAD"))
	release := &upd.Release{Version: nextVersion, Channel: upd.Stable, Published: time.Now().UTC()}
	var sums strings.Builder
	for _, pkg := range []linuxPackage{old, next} {
		for _, a := range []struct {
			file string
			kind upd.Kind
		}{{pkg.archive, upd.KindTarball}, {pkg.image, upd.KindAppImage}} {
			hash, size, err := upd.Sum(a.file)
			if err != nil {
				t.Fatal(err)
			}
			name := filepath.Base(a.file)
			t.Logf("%s %d SHA256 %s", name, size, hash)
			fmt.Fprintf(&sums, "%s  %s\n", hash, name)
			if pkg == next {
				release.Assets = append(release.Assets, upd.Asset{OS: "linux", Arch: "amd64", Kind: a.kind, URL: k.srv.URL + "/" + name, Size: size, SHA256: hash})
			}
		}
	}
	if err := os.WriteFile(filepath.Join(k.web, "SHA256SUMS.txt"), []byte(sums.String()), 0600); err != nil {
		t.Fatal(err)
	}
	k.release, err = upd.Encode(release)
	if err != nil {
		t.Fatal(err)
	}
	k.sig, err = upd.Sign(k.release, priv)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("local update key, no OS signature")
	return k, old, next
}

func (k *kit) mustRun(exe string, env []string, want string, args ...string) {
	k.t.Helper()
	out, err := k.run(exe, env, args...)
	if err != nil || !strings.Contains(out, want) {
		k.t.Fatalf("%s %v: %v\n%s", exe, args, err, out)
	}
}

func (k *kit) testLinux(server *kit, pkg string, existing bool, old, next linuxPackage) {
	t := k.t
	profile := "clean-profile"
	if existing {
		profile = "existing-profile"
	}
	mark := func(phase string) { t.Logf("install linux-amd64/%s/%s/%s checked", pkg, profile, phase) }
	k.home = filepath.Join(t.TempDir(), "Профиль Aego")
	if err := os.Mkdir(k.home, 0755); err != nil {
		t.Fatal(err)
	}
	k.config, k.cache = t.TempDir(), t.TempDir()
	project := filepath.Join(k.home, "Мой проект")
	gameDoc := filepath.Join(project, "project.aego")
	if existing {
		k.mustRun(old.cli, nil, "Created", "new", project)
		k.mustRun(old.cli, nil, "scripts compiled", "edit", project, "--hidden", "--frames", "8", "--debug")
	}
	var env []string
	var exe string
	if pkg == "tar" {
		exe = k.installArchive()
	} else {
		exe = filepath.Join(k.home, "Редактор Aego.AppImage")
		copyFile(t, old.image, exe)
		// The original AppRun launches the editor only. Drive its actual embedded CLI to install the update.
		buildCommand(t, k.home, exe, "--appimage-extract", "usr/bin/aego")
		env = []string{"APPIMAGE=" + exe}
	}
	first := exe
	if pkg == "appimage" {
		first = filepath.Join(k.home, "squashfs-root/usr/bin/aego")
	}
	if got := k.version(first, env...); got != "aego "+oldVersion {
		t.Fatal(got)
	}
	if !existing {
		k.mustRun(first, env, "Created", "new", project)
	}
	launch := func() {
		args := []string{project, "--hidden", "--frames", "8", "--debug"}
		if pkg == "tar" {
			args = append([]string{"edit"}, args...)
		}
		out, err := k.run(exe, nil, args...)
		if err != nil || !strings.Contains(out, "3.3 (Core Profile)") || !strings.Contains(out, "scripts compiled") {
			t.Fatalf("editor launch: %v\n%s", err, out)
		}
	}
	launch()
	before, err := os.ReadFile(gameDoc)
	if err != nil || len(before) == 0 {
		t.Fatal("project missing", err)
	}
	mark("first")
	server.tampered.Store(true)
	if out, err := k.run(first, env, "update", "apply"); err == nil || !strings.Contains(out, "not signed") {
		t.Fatalf("bad manifest %v %s", err, out)
	}
	server.tampered.Store(false)
	k.mustRun(first, env, "installed aego "+nextVersion, "update", "apply")
	var prefix []string
	if pkg == "appimage" {
		prefix = []string{"--cli"}
		got, _, err := upd.Sum(exe)
		want, _, _ := upd.Sum(next.image)
		if err != nil || got != want {
			t.Fatal("AppImage does not match the release")
		}
	}
	cli := func(want string, args ...string) { k.mustRun(exe, nil, want, append(prefix, args...)...) }
	cli("aego "+nextVersion, "version")
	launch()
	mark("upgrade")
	cli("is up to date", "update", "apply")
	launch()
	mark("repeat")
	cli("restored the previous version", "update", "restore")
	if pkg == "appimage" {
		got, _, err := upd.Sum(exe)
		want, _, _ := upd.Sum(old.image)
		if err != nil || got != want {
			t.Fatal("AppImage rollback mismatch")
		}
	} else if v := k.version(exe); v != "aego "+oldVersion {
		t.Fatal(v)
	}
	launch()
	after, err := os.ReadFile(gameDoc)
	if err != nil || string(before) != string(after) {
		t.Fatal("project changed across rollback", err)
	}
	mark("rollback")
}

func TestLinuxPackages(t *testing.T) {
	k, old, next := linuxKit(t)
	for _, pkg := range []string{"tar", "appimage"} {
		for _, existing := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/existing=%t", pkg, existing), func(t *testing.T) {
				session := &kit{t: t, prior: k.prior, web: k.web, srv: k.srv}
				session.testLinux(k, pkg, existing, old, next)
			})
		}
	}
}

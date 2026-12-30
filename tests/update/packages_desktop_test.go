//go:build aego_update && aego_export_smoke && (darwin || windows)

package update

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"go.akarpov.ru/aego/tests/fixture"
	upd "go.akarpov.ru/aego/update"
)

func desktopKit(t *testing.T) (*kit, string, string) {
	t.Helper()
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("GITHUB_SERVER_URL") != "https://github.com" {
		t.Fatal("use an isolated hosted desktop")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := upd.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	k := &kit{t: t, pub: pub, priv: priv, web: t.TempDir(), cache: t.TempDir(), config: t.TempDir(), home: t.TempDir(), prior: oldVersion}
	k.serve()
	return k, previousSource(t, root), root
}

func (k *kit) desktopBuild(src, version, dir string) (string, string) {
	flags := "-s -w -X go.akarpov.ru/aego/update.PublicKey=" + k.pub
	if version != oldVersion {
		flags += " -X go.akarpov.ru/aego/engine.Version=" + version
	}
	build := func(name string) string {
		target := "./cmd/" + name
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		out := filepath.Join(dir, name)
		args := []string{"build", "-trimpath", "-buildvcs=false"}
		if name == "aego-editor.exe" {
			args = append(args, "-tags", "aego_editor")
			flags += " -H=windowsgui"
		}
		buildCommand(k.t, src, "go", append(args, "-ldflags", flags, "-o", out, target)...)
		return out
	}
	cli := build("aego")
	if k.version(cli) != "aego "+version {
		k.t.Fatal("version mismatch", version)
	}
	return cli, build("aego-editor")
}

func (k *kit) describe(file string, kind upd.Kind) upd.Asset {
	k.t.Helper()
	hash, size, err := upd.Sum(file)
	if err != nil || size == 0 {
		k.t.Fatal(file, err)
	}
	name := filepath.Base(file)
	k.t.Logf("%s %d bytes SHA256 %s", name, size, hash)
	return upd.Asset{OS: runtime.GOOS, Arch: runtime.GOARCH, Kind: kind, URL: k.srv.URL + "/" + name, Size: size, SHA256: hash}
}

func (k *kit) fetchUpdate(file string, kind upd.Kind) string {
	k.t.Helper()
	asset := k.describe(file, kind)
	var err error
	k.release, err = upd.Encode(&upd.Release{Version: nextVersion, Channel: upd.Stable, Published: time.Now().UTC(), Assets: []upd.Asset{asset}})
	if err != nil {
		k.t.Fatal(err)
	}
	k.sig, err = upd.Sign(k.release, k.priv)
	if err != nil {
		k.t.Fatal(err)
	}
	src := upd.Source{BaseURL: k.srv.URL, Channel: upd.Stable, Key: k.pub}
	k.tampered.Store(true)
	if _, err := src.Check(k.t.Context()); err == nil {
		k.t.Fatal("tampered manifest accepted")
	}
	k.tampered.Store(false)
	release, err := src.Check(k.t.Context())
	if err != nil || release.Version != nextVersion {
		k.t.Fatal("manifest", err)
	}
	a, err := release.Asset(runtime.GOOS, runtime.GOARCH, kind)
	if err != nil {
		k.t.Fatal(err)
	}
	dst, err := upd.Download(k.t.Context(), nil, a, k.t.TempDir(), nil)
	if err != nil {
		k.t.Fatal(err)
	}
	return dst
}

type desktopProfile struct {
	kit      *kit
	project  string
	document []byte
}

func (k *kit) profile(cli string, existing bool) *desktopProfile {
	k.t.Helper()
	k.home = filepath.Join(k.t.TempDir(), "Профиль Aego")
	if err := os.Mkdir(k.home, 0700); err != nil {
		k.t.Fatal(err)
	}
	k.cache, k.config = k.t.TempDir(), k.t.TempDir()
	d := &desktopProfile{kit: k, project: filepath.Join(k.home, "Мой проект")}
	k.mustRun(cli, d.env(), "Created", "new", d.project)
	if existing {
		defer fixture.DesktopGL(k.t, cli)()
		k.mustRun(cli, d.env(), "scripts compiled", "edit", d.project, "--hidden", "--frames", "8", "--debug")
	}
	data, err := os.ReadFile(filepath.Join(d.project, "project.aego"))
	if err != nil || len(data) == 0 {
		k.t.Fatal("project file missing", err)
	}
	d.document = data
	return d
}

func (d *desktopProfile) env() []string {
	if runtime.GOOS == "windows" {
		return []string{"APPDATA=" + d.kit.config, "LOCALAPPDATA=" + d.kit.cache, "USERPROFILE=" + d.kit.home,
			"GALLIUM_DRIVER=llvmpipe", "LP_NUM_THREADS=2"}
	}
	return []string{"CFFIXED_USER_HOME=" + d.kit.home}
}

func (d *desktopProfile) launch(editor string) {
	d.kit.t.Helper()
	defer fixture.DesktopGL(d.kit.t, editor)()
	d.kit.mustRun(editor, d.env(), "scripts compiled", "--hidden", "--frames", "8", "--debug", d.project)
	current, err := os.ReadFile(filepath.Join(d.project, "project.aego"))
	if err != nil || !bytes.Equal(d.document, current) {
		d.kit.t.Fatal("project changed during package check", err)
	}
}

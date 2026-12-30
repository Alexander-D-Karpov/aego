//go:build aego_update

// Package update runs a real update: two builds of the aego CLI, a release server on loopback, the install.sh layout and an AppImage (D362).
package update

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	upd "go.akarpov.ru/aego/update"
)

type kit struct {
	t        *testing.T
	pub      string
	priv     string
	v1, v2   string
	web      string
	cache    string
	config   string
	srv      *httptest.Server
	release  []byte
	sig      []byte
	tampered atomic.Bool
	prior    string
	home     string
}

// build compiles the aego CLI at a version, trusting the kit's key.
func (k *kit) build(dir, version string) string {
	k.t.Helper()
	out := filepath.Join(k.t.TempDir(), "aego")
	ld := "-X go.akarpov.ru/aego/update.PublicKey=" + k.pub
	if version != "" {
		ld += " -X go.akarpov.ru/aego/engine.Version=" + version
	}
	cmd := exec.Command("go", "build", "-o", out, "-ldflags", ld, "./cmd/aego")
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		k.t.Fatalf("build %s: %v\n%s", version, err, b)
	}
	return out
}

func setup(t *testing.T) *kit {
	t.Helper()
	pub, priv, err := upd.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	k := &kit{t: t, pub: pub, priv: priv, web: t.TempDir(), cache: t.TempDir(), config: t.TempDir()}
	root := filepath.Join("..", "..")
	k.home = t.TempDir()
	k.prior = "0.99.1"
	if source := os.Getenv("AEGO_PREVIOUS_SOURCE"); source != "" {
		if !filepath.IsAbs(source) {
			t.Fatal("AEGO_PREVIOUS_SOURCE must point to a clean absolute source directory")
		}
		k.prior = "0.15.1"
		k.v1 = k.build(source, "")
	} else {
		k.v1 = k.build(root, k.prior)
	}
	k.v2 = k.build(root, "0.99.2")
	k.serve()
	tarball(t, filepath.Join(k.web, "aego-v0.99.2-linux-amd64.tar.gz"), "aego-v0.99.2-linux-amd64", k.v2, "0.99.2")
	copyFile(t, k.v2, filepath.Join(k.web, "Aego-0.99.2-x86_64.AppImage"))
	r := &upd.Release{Version: "0.99.2", Channel: upd.Stable, Published: time.Now().UTC()}
	for _, a := range []struct {
		file string
		kind upd.Kind
	}{{"aego-v0.99.2-linux-amd64.tar.gz", upd.KindTarball}, {"Aego-0.99.2-x86_64.AppImage", upd.KindAppImage}} {
		sum, size, err := upd.Sum(filepath.Join(k.web, a.file))
		if err != nil {
			t.Fatal(err)
		}
		r.Assets = append(r.Assets, upd.Asset{OS: "linux", Arch: "amd64", Kind: a.kind, URL: k.srv.URL + "/" + a.file, Size: size, SHA256: sum})
	}
	if k.release, err = upd.Encode(r); err != nil {
		t.Fatal(err)
	}
	if k.sig, err = upd.Sign(k.release, priv); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k *kit) serve() {
	k.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			base := "http://" + r.Host + "/"
			_ = json.NewEncoder(w).Encode(map[string]any{"assets": []map[string]string{
				{"browser_download_url": base + "aego-" + k.prior + "-linux-amd64.tar.gz"},
				{"browser_download_url": base + "SHA256SUMS.txt"},
			}})
		case "/stable/release.json":
			data := k.release
			if k.tampered.Load() {
				data = append([]byte(" "), data...)
			}
			w.Write(data)
		case "/stable/release.json.sig":
			w.Write(k.sig)
		default:
			http.ServeFile(w, r, filepath.Join(k.web, filepath.Base(r.URL.Path)))
		}
	}))
	k.t.Cleanup(k.srv.Close)
}

// run starts an installed aego with the kit's server and a clean user cache and config.
func (k *kit) run(exe string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(k.t.Context(), exe, args...)
	cmd.Dir = k.home
	cmd.Env = k.env()
	cmd.Env = append(cmd.Env, env...)
	b, err := cmd.CombinedOutput()
	return string(b), err
}

func (k *kit) version(exe string, env ...string) string {
	k.t.Helper()
	out, err := k.run(exe, env, "version")
	if err != nil {
		k.t.Fatalf("aego version: %v\n%s", err, out)
	}
	return strings.TrimSpace(out)
}

func (k *kit) env() []string {
	return append(os.Environ(), "HOME="+k.home, "AEGO_API="+k.srv.URL, "AEGO_UPDATE_URL="+k.srv.URL, "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1", "XDG_CACHE_HOME="+k.cache, "XDG_CONFIG_HOME="+k.config, "XDG_DATA_HOME="+k.home, "XDG_STATE_HOME="+k.home, "SDL_AUDIO_DRIVER=dummy", "SDL_AUDIODRIVER=dummy")
}

func (k *kit) install() string {
	k.t.Helper()
	top := "aego-" + k.prior + "-linux-amd64"
	name := top + ".tar.gz"
	archive := filepath.Join(k.web, name)
	tarball(k.t, archive, top, k.v1, k.prior)
	sum, _, err := upd.Sum(archive)
	if err != nil {
		k.t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(k.web, "SHA256SUMS.txt"), []byte(sum+"  "+name+"\n"), 0600); err != nil {
		k.t.Fatal(err)
	}
	return k.installArchive()
}

func (k *kit) installArchive() string {
	k.t.Helper()
	prefix := filepath.Join(k.home, "Редактор Aego")
	cmd := exec.Command("sh", "../../tools/release/install.sh", "--no-deps", "--no-desktop", "--prefix", prefix)
	cmd.Env = k.env()
	if b, err := cmd.CombinedOutput(); err != nil {
		k.t.Fatalf("install.sh: %v\n%s", err, b)
	}
	k.t.Setenv("PATH", filepath.Join(prefix, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	path, err := exec.LookPath("aego")
	if err != nil || path != filepath.Join(prefix, "bin", "aego") {
		k.t.Fatal(path, err)
	}
	return "aego"
}

func TestTarballUpdateRestoreAndRollback(t *testing.T) {
	k := setup(t)
	aego := k.install()
	if v := k.version(aego); !strings.Contains(v, k.prior) {
		t.Fatalf("installed %q", v)
	}
	game := filepath.Join(t.TempDir(), "game")
	if out, err := k.run(aego, nil, "new", game); err != nil {
		t.Fatalf("aego new: %v\n%s", err, out)
	}
	k.tampered.Store(true)
	if out, err := k.run(aego, nil, "update", "apply"); err == nil || !strings.Contains(out, "not signed") {
		t.Fatalf("a changed release.json was installed: %v\n%s", err, out)
	}
	k.tampered.Store(false)
	if out, err := k.run(aego, nil, "update", "apply"); err != nil {
		t.Fatalf("aego update apply: %v\n%s", err, out)
	}
	if v := k.version(aego); !strings.Contains(v, "0.99.2") {
		t.Fatalf("after the update aego is %q", v)
	}
	if out, err := k.run(aego, nil, "update", "restore"); err != nil {
		t.Fatalf("aego update restore: %v\n%s", err, out)
	}
	if v := k.version(aego); !strings.Contains(v, k.prior) {
		t.Fatalf("after restore aego is %q", v)
	}
	if out, err := k.run(aego, nil, "update", "apply"); err != nil {
		t.Fatalf("second apply: %v\n%s", err, out)
	}
	// the new version's first run dies before its trial ends, so the next start goes back to the previous build
	cmd := exec.Command(aego, "mcp")
	cmd.Env = k.env()
	cmd.Dir = game
	stdin, _ := cmd.StdinPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	cmd.Process.Signal(syscall.SIGKILL)
	cmd.Wait()
	stdin.Close()
	if v := k.version(aego); !strings.Contains(v, k.prior) {
		t.Fatalf("a version that crashed in its trial was kept: %q", v)
	}
	if v := k.version(aego); !strings.Contains(v, k.prior) {
		t.Fatalf("the rollback did not stick: %q", v)
	}
}

func TestAppImageUpdate(t *testing.T) {
	k := setup(t)
	img := filepath.Join(t.TempDir(), "Aego-x86_64.AppImage")
	copyFile(t, k.v1, img)
	env := []string{"APPIMAGE=" + img}
	if out, err := k.run(img, env, "update", "apply"); err != nil {
		t.Fatalf("aego update apply: %v\n%s", err, out)
	}
	if v := k.version(img, env...); !strings.Contains(v, "0.99.2") {
		t.Fatalf("after the update the AppImage is %q", v)
	}
	if out, err := k.run(img, env, "update", "restore"); err != nil {
		t.Fatalf("restore: %v\n%s", err, out)
	}
	if v := k.version(img, env...); !strings.Contains(v, k.prior) {
		t.Fatalf("after restore the AppImage is %q", v)
	}
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o755); err != nil {
		t.Fatal(err)
	}
}

// tarball packs a binary as release.sh does: one folder with bin/aego.
func tarball(t *testing.T, path, top, bin, version string) {
	t.Helper()
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	write := func(name string, mode int64, data []byte) {
		t.Helper()
		if err := tw.WriteHeader(&tar.Header{Name: top + "/" + name, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	write("VERSION", 0644, []byte("v"+version+"\n"))
	write("bin/aego", 0755, data)
	for _, err := range []error{tw.Close(), gz.Close(), f.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

//go:build aego_export_smoke && amd64

package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const studioBaseline = "d836b002158c2c42e67cb468dbd0761e40d7735d"

func studioRun(t *testing.T, dir string, cmd string, args ...string) string {
	t.Helper()
	c := exec.CommandContext(t.Context(), cmd, args...)
	c.Dir = dir
	b, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", cmd, err, b)
	}
	return strings.TrimSpace(string(b))
}

func studioTLS(t *testing.T, dir string) tls.Certificate {
	t.Helper()
	key := []string{"-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes"}
	studioRun(t, dir, "openssl", append([]string{"req", "-new", "-x509", "-days", "1", "-subj", "/CN=Studio fixture",
		"-addext", "basicConstraints=critical,CA:TRUE", "-addext", "keyUsage=critical,keyCertSign,cRLSign",
		"-addext", "subjectKeyIdentifier=hash", "-keyout", "ca.key", "-out", "ca.pem"}, key...)...)
	studioRun(t, dir, "openssl", append([]string{"req", "-new", "-subj", "/CN=127.0.0.1", "-keyout", "server.key", "-out", "server.csr"}, key...)...)
	if err := os.WriteFile(filepath.Join(dir, "extensions"), []byte("subjectAltName=IP:127.0.0.1\nextendedKeyUsage=serverAuth\nbasicConstraints=CA:FALSE\nsubjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid:always\n"), 0600); err != nil {
		t.Fatal(err)
	}
	studioRun(t, dir, "openssl", "x509", "-req", "-in", "server.csr",
		"-CA", "ca.pem", "-CAkey", "ca.key", "-CAcreateserial", "-days", "1",
		"-extfile", "extensions", "-out", "server.pem")
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, "server.pem"), filepath.Join(dir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ca.pem")
	ca, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", path)
	t.Setenv("AEGO_STUDIO_FIXTURE_CA", path)
	t.Setenv("AEGO_STUDIO_FIXTURE_CA_SHA256", digest(ca))
	t.Setenv("AEGO_STUDIO_FIXTURE_PROFILE_ROOT", dir)
	return cert
}

func TestStudioBrowser(t *testing.T) {
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Flags&net.FlagLoopback == 0 {
		t.Fatal("Studio requires an isolated network namespace with only loopback", err)
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	cert := studioTLS(t, t.TempDir())
	for _, phase := range []string{"baseline", "candidate"} {
		t.Run(phase, func(t *testing.T) {
			src := root
			if phase == "baseline" {
				src = filepath.Join(t.TempDir(), "previous")
				studioRun(t, root, "git", "clone", "--shared", "--quiet", "--no-checkout", root, src)
				studioRun(t, src, "git", "checkout", "--quiet", "--detach", studioBaseline)
			}
			checkStudioBrowser(t, src, phase, cert)
		})
	}
}

func checkStudioBrowser(t *testing.T, root, phase string, cert tls.Certificate) {
	t.Helper()
	temp := t.TempDir()
	site := filepath.Join(temp, "site")
	commit := studioRun(t, root, "git", "rev-parse", "HEAD")
	app, docs := httptest.NewUnstartedServer(nil), httptest.NewUnstartedServer(nil)
	defer app.Close()
	defer docs.Close()
	origin := func(s *httptest.Server) string { return "https://" + s.Listener.Addr().String() }
	version, err := sourceEngineVersion(root)
	if err != nil {
		t.Fatal(err)
	}
	id := "studio-" + commit[:12]
	tool := filepath.Join(temp, "studio")
	studioRun(t, root, "go", "build", "-o", tool, "./tools/artstudio/release")
	studioRun(t, root, tool, "build", "-release", "-id", id, "-out", site,
		"-app-origin", origin(app), "-docs-origin", origin(docs), "-aego-version", version)
	m, hash, err := verify(site, "")
	if err != nil || m.Commit != commit || m.BuildID != id || !m.Release {
		t.Fatal("invalid Studio build", err)
	}
	for _, s := range []*httptest.Server{app, docs} {
		s.Config.Handler = staticSite(site, m, s == docs)
		s.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		s.StartTLS()
	}
	base := fmt.Sprintf("%s/r/%s/", app.URL, id)
	info, err := httpCheck(t.Context(), base, site, hash)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(commit, info)
	python := os.Getenv("ARTSTUDIO_PYTHON")
	if python == "" {
		python = "python3"
	}
	for _, browser := range []string{"chromium", "firefox"} {
		dir := filepath.Join(temp, browser)
		output := studioRun(t, root, python, "-B", "tools/artstudio/release/tests/browser_e2e.py",
			"--artifact", site, "--app-url", base, "--docs-url", docs.URL+"/", "--evidence", dir,
			"--browser", browser, "--executable", os.Getenv("ARTSTUDIO_"+strings.ToUpper(browser)+"_EXECUTABLE"))
		data, err := os.ReadFile(filepath.Join(dir, "browser.json"))
		if err != nil {
			t.Fatal(err)
		}
		var report struct {
			Status, Browser, BrowserVersion, ManifestSHA256, SourceSHA256 string
			Checks                                                        []string
		}
		if err = json.Unmarshal(data, &report); err != nil || report.Status != "PASS" || report.Browser != browser ||
			report.ManifestSHA256 != hash || report.SourceSHA256 != m.SourceSHA256 {
			t.Fatal("unexpected browser report", err, output)
		}
		for _, step := range []string{"served-manifest-matches-artifact", "create-32x32-via-ui", "pointer-stroke-undo-redo", "indexeddb-dirty-recovery-after-reload"} {
			if !slices.Contains(report.Checks, step) || !slices.Contains(strings.Split(output, "\n"), "PASS "+step) {
				t.Fatal("missing Studio check", step)
			}
		}
		t.Log(browser, report.BrowserVersion, report.Checks)
		t.Logf("%s/studio %s checked", phase, browser)
	}
}

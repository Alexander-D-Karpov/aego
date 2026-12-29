package export

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/app/export/icon"
	"go.akarpov.ru/aego/app/export/webaudio"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine/problems"
	"go.akarpov.ru/aego/engine/res"
	"go.akarpov.ru/aego/runtime/bundle"
)

//go:embed web
var webFS embed.FS

const (
	CodeWebAsset  = "EXP010"
	CodeWebNative = "EXP011"
	CodeWebMP3    = "EXP012"
	WebWasm       = "game.wasm"
	WebFiles      = "files.json"
	WebBudget     = 8 << 20
	webExec       = "wasm_exec.js"
	webLoader     = "loader.js"
	webDelivery   = "delivery.js"
	webIndex      = "index.html"
	webIcon       = "favicon.png"
	webIconSize   = 64
	buildKeyLen   = 12
)

var webIndexTmpl = template.Must(template.ParseFS(webFS, "web/"+webIndex))

var webCompressed = map[string]bool{".wasm": true, ".js": true, ".html": true, ".json": true, ".aetext": true}

type webFile struct {
	Blocks  []content.Block `json:"-"`
	Path    string          `json:"path"`
	Size    int64           `json:"size"`
	Range   bool            `json:"range,omitempty"`
	SHA256  string          `json:"sha256,omitempty"`
	Startup [][2]uint64     `json:"startup,omitempty"`
}

type webList struct {
	Generation string    `json:"generation,omitempty"`
	Wasm       int64     `json:"wasm"`
	WasmGzip   int64     `json:"wasmGzip"`
	Manifest   webFile   `json:"manifest"`
	Files      []webFile `json:"files"`
}

type webPage struct {
	StartMuted     bool
	DirectTouch    bool
	Recording      bool
	RecordingIcons map[string]string
	Title          string
	Build          string
	Icon           bool
}

// Reuse only the shape of each bundled icon. The web template owns the SVG and its attributes.
func recordingIcons() (map[string]string, error) {
	out := make(map[string]string)
	for _, name := range []string{"view.recording", "view.capture", "anim.record", "play.pause", "play.start", "play.stop", "ui.close", "file.download"} {
		data, err := fs.ReadFile(res.FS(), "icons/src/"+name+".svg")
		if err != nil {
			return nil, err
		}
		var svg struct {
			ViewBox string `xml:"viewBox,attr"`
			Paths   []struct {
				D string `xml:"d,attr"`
			} `xml:"path"`
		}
		if err := xml.Unmarshal(data, &svg); err != nil {
			return nil, err
		}
		if svg.ViewBox != "0 0 16 16" || len(svg.Paths) != 1 || svg.Paths[0].D == "" {
			return nil, fmt.Errorf("invalid recording icon %q", name)
		}
		out[name] = svg.Paths[0].D
	}
	return out, nil
}

func webUnsupported(asset.ArtifactKind) bool {
	return false
}

func CheckWeb(s *Snapshot, native bool) []problems.Diagnostic {
	var out []problems.Diagnostic
	if native {
		out = append(out, diag(CodeWebNative, problems.Warning,
			"the native Go module is compiled to WebAssembly: it must build without cgo and must not use files, processes or the network", "native/"))
	}
	_, ffmpegErr := exec.LookPath("ffmpeg")
	s.idx.Each(func(e *asset.Entry) {
		if ffmpegErr != nil && strings.EqualFold(filepath.Ext(e.Source), ".mp3") {
			out = append(out, diag(CodeWebMP3, problems.Warning, e.Source+" is an mp3; it is converted to ogg on import, which needs ffmpeg in PATH", e.Source))
		}
		if e.Missing || s.exportSkip(e) || !webUnsupported(e.Kind) {
			return
		}
		out = append(out, diag(CodeWebAsset, problems.Warning, e.Source+" is a "+string(e.Kind)+" asset, which the web runtime cannot load", e.Source))
	})
	return out
}

func goRoot() (string, error) {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return "", errs.Wrap(err, errs.BuildFailed, "cannot ask the Go toolchain for GOROOT")
	}
	return strings.TrimSpace(string(out)), nil
}

func wasmExecPath(root string) (string, error) {
	for _, p := range []string{filepath.Join(root, "lib", "wasm", webExec), filepath.Join(root, "misc", "wasm", webExec)} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errs.New(errs.BuildFailed, "the Go toolchain has no "+webExec, log.F("goroot", root))
}

func writeFile(path string, data []byte, what string) error {
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return errs.Wrap(err, errs.VFSIO, "cannot write "+what).With(log.F("path", path))
	}
	return nil
}

func gzipped(raw []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(raw)
	zw.Close()
	return buf.Bytes()
}

func (j *job) precompress(path, brotli string) (int64, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, errs.Wrap(err, errs.VFSIO, "cannot read a file to compress").With(log.F("path", path))
	}
	gz := gzipped(raw)
	if len(gz) >= len(raw)*9/10 {
		return int64(len(raw)), nil
	}
	if err := writeFile(path+".gz", gz, "a compressed copy"); err != nil {
		return 0, err
	}
	if brotli != "" {
		quality := "11"
		if j.profile == bundle.Development {
			quality = "4"
		}
		if out, err := exec.CommandContext(j.ctx(), brotli, "-f", "-k", "-q", quality, path).CombinedOutput(); err != nil {
			return 0, errs.New(errs.BuildFailed, "brotli failed: "+strings.TrimSpace(string(out)), log.F("path", path))
		}
	}
	return int64(len(gz)), nil
}

func (j *job) webTitle() string {
	if t := strings.TrimSpace(j.p.Window.Title); t != "" {
		return t
	}
	return AppName(j.p)
}

// webBuild keys the page's ?v= URLs on the data, the runtime and both scripts, so a new engine gets new URLs under immutable caching.
func (j *job) webBuild(scripts ...[]byte) (string, error) {
	wasm, err := os.ReadFile(j.l.binary())
	if err != nil {
		return "", errs.Wrap(err, errs.VFSIO, "cannot read the web runtime")
	}
	h := sha256.New()
	h.Write([]byte(j.rep.Hash))
	h.Write(wasm)
	for _, s := range scripts {
		h.Write(s)
	}
	return hex.EncodeToString(h.Sum(nil))[:buildKeyLen], nil
}

func (j *job) packWeb() error {
	var brotli string
	if os.Getenv("AEGO_WEB_BROTLI") != "off" {
		brotli, _ = exec.LookPath("brotli")
	}
	size, err := j.precompress(j.l.binary(), brotli)
	if err != nil {
		return err
	}
	j.rep.BinaryGzip = size
	if err := j.writeWebFiles(); err != nil {
		return err
	}
	return j.compressWeb(brotli)
}

func (j *job) writeWebFiles() error {
	src, err := wasmExecPath(j.goroot)
	if err != nil {
		return err
	}
	exec, err := os.ReadFile(src)
	if err != nil {
		return errs.Wrap(err, errs.VFSIO, "cannot read "+webExec)
	}
	if err := writeFile(filepath.Join(j.out, webExec), exec, webExec); err != nil {
		return err
	}
	loader, err := fs.ReadFile(webFS, "web/"+webLoader)
	if err != nil {
		return err
	}
	delivery, err := webFS.ReadFile("web/" + webDelivery)
	if err != nil {
		return err
	}
	loader = bytes.Join([][]byte{[]byte("(() => {"), delivery, loader, []byte("})();")}, []byte("\n"))
	if j.p.Window.AllowRecording {
		recorder, err := fs.ReadFile(webFS, "web/recording.js")
		if err != nil {
			return err
		}
		loader = append(append(recorder, '\n'), loader...)
	}
	if err := writeFile(filepath.Join(j.out, webLoader), loader, webLoader); err != nil {
		return err
	}
	host, worker, err := webaudio.Scripts(j.opt.Engine, j.out)
	if err != nil {
		return err
	}
	reactor, err := os.ReadFile(filepath.Join(j.out, webaudio.Reactor))
	if err != nil || len(reactor) < 4 || len(reactor) > webaudio.MaxReactorBytes || string(reactor[:4]) != "\x00asm" {
		return errs.New(errs.BuildFailed, "the web audio reactor is missing or invalid")
	}
	if j.icon != nil {
		data, err := icon.PNG(icon.Sized(j.icon, webIconSize))
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(j.out, webIcon), data, "the icon"); err != nil {
			return err
		}
	}
	manifest := webFile{Path: bundle.ManifestFile, Size: j.manifestSize}
	raw, err := os.ReadFile(filepath.Join(j.l.data, manifest.Path))
	if err != nil {
		return err
	}
	if int64(len(raw)) != manifest.Size {
		return fmt.Errorf("web manifest changed during export")
	}
	sum := sha256.Sum256(raw)
	manifest.SHA256 = hex.EncodeToString(sum[:])
	list, err := json.Marshal(webList{Generation: j.generation, Wasm: j.rep.BinarySize, WasmGzip: j.rep.BinaryGzip, Manifest: manifest, Files: j.files})
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(j.l.data, WebFiles), list, WebFiles); err != nil {
		return err
	}
	build, err := j.webBuild(exec, loader, host, worker, reactor, list)
	if err != nil {
		return err
	}
	var page bytes.Buffer
	params := webPage{StartMuted: j.opt.StartMuted, Title: j.webTitle(), Build: build, Icon: j.icon != nil, DirectTouch: j.p.Window.DirectTouch, Recording: j.p.Window.AllowRecording}
	if params.Recording {
		if params.RecordingIcons, err = recordingIcons(); err != nil {
			return err
		}
	}
	if err := webIndexTmpl.Execute(&page, params); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(j.out, webIndex), page.Bytes(), webIndex); err != nil {
		return err
	}
	if j.opt.hasCatalog() {
		if err := j.packOffline(build); err != nil {
			return err
		}
	}
	return nil
}

func (j *job) compressWeb(brotli string) error {
	art := filepath.Join(j.l.data, bundle.ArtifactsDir)
	wasm := j.l.binary()
	return filepath.WalkDir(j.out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		// The artifact directory accepts arbitrary prepared formats, but an encoding sidecar is never itself a source for another one.
		ext := filepath.Ext(p)
		if p == wasm || ext == ".gz" || ext == ".br" || (!webCompressed[ext] && filepath.Dir(p) != art) {
			return nil
		}
		_, err = j.precompress(p, brotli)
		return err
	})
}

package crash

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/trace"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/format/aetext"
)

const (
	maxSection = 8 << 20
	maxReport  = 16 << 20
	maxStored  = 128 << 20
	maxReports = 32
)

var errReportLimit = errors.New("crash report size limit")
var pruning sync.Mutex

func limited(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.Clone(s[:n])
}

type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxSection {
		return 0, errReportLimit
	}
	return b.Buffer.Write(p)
}

type section struct {
	File   string
	Bytes  int
	SHA256 string
}
type manifest struct {
	Version  int
	Sections []section
	Omitted  []string
}

func storeFile(dir *os.Root, name string, b []byte) error {
	f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err == nil {
		err = ce
	}
	if err != nil {
		_ = dir.Remove(name)
	}
	return err
}

func parentDir(b Bundle) (*os.Root, error) {
	if b.Dir != "" {
		if err := os.MkdirAll(b.Dir, 0700); err != nil {
			return nil, err
		}
		return os.OpenRoot(b.Dir)
	}
	if b.Root == "" {
		return nil, errors.New("report directory unavailable")
	}
	if err := os.MkdirAll(b.Root, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(b.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := filepath.FromSlash(Dir)
	if err := root.MkdirAll(path, 0700); err != nil {
		return nil, err
	}
	return root.OpenRoot(path)
}

func Write(b Bundle) (string, error) { return publish(b, time.Now(), storeFile) }

func publish(b Bundle, now time.Time, save func(*os.Root, string, []byte) error) (path string, err error) {
	defer func() {
		if recover() != nil {
			path = ""
			err = errors.New("crash collector failed")
		}
	}()
	parent, err := parentDir(b)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	name := now.UTC().Format("20060102-150405.000000000") + "-" + rand.Text()
	temp := ".pending-" + name
	if err := parent.Mkdir(temp, 0700); err != nil {
		return "", err
	}
	defer func() {
		if path == "" {
			_ = parent.RemoveAll(temp)
		}
	}()
	dir, err := parent.OpenRoot(temp)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	clean := sanitizer()
	report := manifest{Version: 1}
	for _, miss := range b.Omitted[:min(16, len(b.Omitted))] {
		report.Omitted = append(report.Omitted, limited(miss, 64))
	}
	total := 0
	put := func(file string, data []byte) error {
		if len(data) > maxSection {
			return errReportLimit
		}
		data = []byte(clean(string(data)))
		if len(data) > maxSection || total+len(data) > maxReport-16384 {
			return errReportLimit
		}
		if err := save(dir, file, data); err != nil {
			return err
		}
		read, err := dir.Open(file)
		if err != nil {
			return err
		}
		defer read.Close()
		sum := sha256.Sum256(data)
		digest := sha256.New()
		if n, err := io.Copy(digest, io.LimitReader(read, int64(len(data)+1))); err != nil || n != int64(len(data)) || !bytes.Equal(sum[:], digest.Sum(nil)) {
			return errors.New("report verification failed")
		}
		report.Sections = append(report.Sections, section{file, len(data), fmt.Sprintf("%x", sum)})
		total += len(data)
		return nil
	}
	info := &aetext.Node{Head: "crash"}
	field := func(k, v string) {
		info.Fields = append(info.Fields, aetext.Field{Name: k, Value: aetext.String(clean(limited(v, 2048)))})
	}
	field("kind", b.Kind)
	field("where", b.Where)
	if b.Recording != ([32]byte{}) {
		field("recording", fmt.Sprintf("%x", b.Recording))
	}
	field("time", now.Format(time.RFC3339))
	if b.Code != "" {
		field("code", b.Code)
	}
	if b.Panic != nil {
		switch v := b.Panic.(type) {
		case string:
			field("message", v)
		default:
			field("message", fmt.Sprintf("%T", v))
		}
	}
	field("engine", engine.Version)
	field("go", runtime.Version())
	field("os", runtime.GOOS+"/"+runtime.GOARCH)
	if runtime.GOOS != "js" {
		field("pid", fmt.Sprint(os.Getpid()))
	}
	for _, kv := range b.Info[:min(len(b.Info), 16)] {
		switch kv[0] {
		case "project", "game", "gameVersion", "profile", "target", "gpu", "modules":
			field(kv[0], kv[1])
		}
	}
	if err := put("info.aetext", aetext.Write(info)); err != nil {
		return "", err
	}
	optional := func(name string, build func() ([]byte, error)) {
		var cause error
		defer func() {
			if recover() != nil {
				cause = errors.New("collector panicked")
			}
			if cause != nil {
				_ = dir.Remove(name)
				reason := "write failed"
				if errors.Is(cause, errReportLimit) {
					reason = "size limit"
				}
				report.Omitted = append(report.Omitted, name+": "+reason)
			}
		}()
		var data []byte
		if data, cause = build(); cause == nil && len(data) > 0 {
			cause = put(name, data)
		}
	}
	optional("go.stack", func() ([]byte, error) { return b.Stack, nil })
	optional("script.stack", func() ([]byte, error) {
		if len(b.Script) > maxSection {
			return nil, errReportLimit
		}
		return []byte(b.Script), nil
	})
	if b.Events != nil {
		optional("events.log", func() ([]byte, error) {
			var out limitedBuffer
			for _, ev := range b.Events.Snapshot(nil) {
				if _, err := out.Write([]byte(ev.Line(b.Names) + "\n")); err != nil {
					return nil, err
				}
			}
			return out.Bytes(), nil
		})
	}
	if b.Log != nil {
		optional("log.txt", func() ([]byte, error) {
			if !b.Log.mu.TryLock() {
				return nil, errors.New("busy log")
			}
			defer b.Log.mu.Unlock()
			return []byte(strings.Join(b.Log.copyLines(), "\n") + "\n"), nil
		})
	}
	if b.Trace != nil {
		optional("trace.json", func() ([]byte, error) {
			if b.Trace.Frames() == 0 {
				return nil, nil
			}
			var out limitedBuffer
			err := trace.WriteChrome(&out, b.Trace, b.Trace.Snapshot(b.Trace.Frames()))
			return out.Bytes(), err
		})
	}
	optional("scene.aescene", func() ([]byte, error) { return b.Scene, nil })
	data, err := json.Marshal(report)
	if err != nil {
		return "", err
	}
	if err := put("manifest.json", data); err != nil {
		return "", err
	}
	if err := dir.Close(); err != nil {
		return "", err
	}
	if err := parent.Rename(temp, name); err != nil {
		return "", err
	}
	path = filepath.Join(parent.Name(), name)
	prune(parent)
	return path, nil
}

// Only retire reports published by this writer. Preserve old folders and user attachments.
func prune(parent *os.Root) {
	pruning.Lock()
	defer pruning.Unlock()
	f, err := parent.Open(".")
	if err != nil {
		return
	}
	defer f.Close()
	entries, err := f.ReadDir(4097)
	if err != nil && !errors.Is(err, io.EOF) || len(entries) > 4096 {
		return
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() > entries[j].Name() })
	count, total := 0, int64(0)
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || len(name) != 25+1+26 || name[25] != '-' || strings.Trim(name[26:], "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
			continue
		}
		if _, err := time.Parse("20060102-150405.000000000", name[:25]); err != nil {
			continue
		}
		n, valid := reportBytes(parent, name)
		if !valid {
			continue
		}
		total += n
		count++
		if count > maxReports || total > maxStored {
			retire(parent, name)
		}
	}
}

func reportBytes(parent *os.Root, name string) (int64, bool) {
	d, err := parent.OpenRoot(name)
	if err != nil {
		return 0, false
	}
	defer d.Close()
	f, err := d.Open(".")
	if err != nil {
		return 0, false
	}
	defer f.Close()
	files, err := f.ReadDir(9)
	if err != nil || len(files) > 8 {
		return 0, false
	}
	var size int64
	var header, manifest bool
	for _, e := range files {
		switch e.Name() {
		case "info.aetext":
			header = true
		case "manifest.json":
			manifest = true
		case "go.stack", "script.stack", "trace.json", "events.log", "log.txt", "scene.aescene":
		default:
			return 0, false
		}
		stat, err := e.Info()
		if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxSection {
			return 0, false
		}
		size += stat.Size()
	}
	return size, header && manifest
}

// A concurrently added file must never be recursively removed with an old report.
func retire(parent *os.Root, name string) {
	d, err := parent.OpenRoot(name)
	if err != nil {
		return
	}
	for _, file := range []string{"scene.aescene", "trace.json", "log.txt", "events.log", "go.stack", "script.stack", "info.aetext", "manifest.json"} {
		_ = d.Remove(file)
	}
	d.Close()
	_ = parent.Remove(name)
}

// WorkerHandler records only thread-local data before Jobs rethrows the panic.
func WorkerHandler(root, dir string) func(any, []byte) {
	return func(value any, stack []byte) {
		if root == "" && dir == "" {
			return
		}
		_, _ = Write(Bundle{Root: root, Dir: dir, Kind: "panic", Where: "worker", Panic: value, Stack: stack, Omitted: []string{"main thread state unavailable"}})
	}
}

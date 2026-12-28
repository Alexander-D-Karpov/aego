package crash

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/engine"
)

func TestConcurrentReports(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Go(func() {
			if _, err := publish(Bundle{Dir: dir, Kind: "panic", Stack: []byte("stack")}, now, storeFile); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 6 {
		t.Fatal(entries, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".pending-") {
			t.Fatal(e.Name())
		}
		for _, file := range []string{"", "info.aetext", "manifest.json", "go.stack"} {
			info, err := os.Stat(filepath.Join(dir, e.Name(), file))
			if err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&077 != 0 {
				t.Fatal(info, err)
			}
		}
	}
}

func TestIncompleteCrash(t *testing.T) {
	root := t.TempDir()
	b := Bundle{Dir: root, Kind: "panic", Stack: []byte("stack"), Scene: make([]byte, maxSection+1), Script: "scripts/p.aes:9 code", Log: NewRing(0)}
	b.Log.mu.Lock()
	defer b.Log.mu.Unlock()
	now := time.Now()
	for _, file := range []string{"info.aetext", "manifest.json", "go.stack"} {
		path, err := publish(b, now, func(dir *os.Root, name string, data []byte) error {
			if file == name {
				return errors.New("disk full")
			}
			if name == "script.stack" {
				panic("second failure")
			}
			return storeFile(dir, name, data)
		})
		if file != "go.stack" {
			if path != "" || err == nil {
				t.Fatal("accepted incomplete required file", file)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(path, "manifest.json"))
		var m manifest
		if err != nil || json.Unmarshal(data, &m) != nil || len(m.Omitted) != 4 || len(m.Sections) != 1 {
			t.Fatal(string(data), err)
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
}

func TestRetireOnlyOwnedReports(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "20260505-040404.901")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	for i := range maxReports + 3 {
		if _, err := publish(Bundle{Dir: dir}, time.Unix(int64(i), 0), storeFile); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != maxReports+1 {
		t.Fatal(len(entries), err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerReportPreservesFailure(t *testing.T) {
	const key = "AEGO_TEST_CRASH_CHILD_DIR"
	if os.Getenv(key) != "" {
		dir := os.Getenv(key)
		e, err := engine.NewBuilder(engine.Config{Headless: true, ResRoot: dir, UserRoot: dir}).WithLogger(log.Nop()).Build()
		if err != nil {
			t.Fatal(err)
		}
		e.Jobs().SetPanicHandler(WorkerHandler("", filepath.Join(dir, "reports")))
		e.Jobs().Submit(func() { panic("isolated worker test") })
		time.Sleep(10 * time.Second)
		t.Fatal("worker never failed")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerReportPreservesFailure$")
	cmd.Env = append(os.Environ(), key+"="+dir)
	out, err := cmd.CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("panic: isolated worker test")) {
		t.Fatalf("%s %v", out, err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "reports", "*", "go.stack"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if data, err := os.ReadFile(files[0]); err != nil || !bytes.Contains(data, []byte("TestWorkerReportPreservesFailure")) {
		t.Fatal(string(data), err)
	}
}

func TestReportWriteInterrupted(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	b := Bundle{Dir: dir, Kind: "panic", Stack: []byte("first")}
	old, err := publish(b, now, storeFile)
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(filepath.Join(old, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	b.Stack = []byte("second")
	interrupted := false
	name, err := publish(b, now, func(d *os.Root, file string, data []byte) error {
		if file != "manifest.json" {
			return storeFile(d, file, data)
		}
		if err := storeFile(d, file, data[:len(data)/2]); err != nil {
			return err
		}
		interrupted = true
		panic("interrupted writer")
	})
	if !interrupted || name != "" || err == nil {
		t.Fatal(interrupted, name, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(old) {
		t.Fatal(entries, err)
	}
	for file, want := range map[string][]byte{"manifest.json": first, "go.stack": []byte("first")} {
		got, err := os.ReadFile(filepath.Join(old, file))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal(file, string(got), err)
		}
	}
}

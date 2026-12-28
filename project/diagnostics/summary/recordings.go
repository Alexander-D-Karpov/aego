package summary

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"go.akarpov.ru/aego/project/scenario"
)

func diagnosticsDir(project string) (*os.Root, error) {
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, dir := range []string{".aego", ".aego/diagnostics"} {
		info, err := root.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("expected a local diagnostics directory")
		}
	}
	return root.OpenRoot(".aego/diagnostics")
}

func openDiagnostic(dir *os.Root, name string) (*os.File, error) {
	if len(name) > 128 || !strings.HasPrefix(name, "diagnostic-") || !strings.HasSuffix(name, ".zip") || strings.ContainsAny(name, "/\\:") {
		return nil, errors.New("invalid recording name")
	}
	st, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 96<<10 {
		return nil, errors.New("expected a private recording up to 96 KiB")
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	if current, err := f.Stat(); err != nil || !os.SameFile(st, current) {
		f.Close()
		return nil, errors.New("recording changed during open")
	}
	return f, nil
}

// ScenarioRecordings runs on a worker. Ordinary crash reports share this directory.
func ScenarioRecordings(project, engine, id string, fixture [32]byte) ([]scenario.SavedRecording, error) {
	root, err := diagnosticsDir(project)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(1025)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(names) > 1024 {
		return nil, errors.New("too many files in .aego/diagnostics")
	}
	want := fmt.Sprintf("%x", fixture)
	var out []scenario.SavedRecording
	for _, name := range names {
		f, err := openDiagnostic(root, name)
		if err != nil {
			continue
		}
		r, _, err := readScenario(f, engine, "")
		info, statErr := f.Stat()
		f.Close()
		if err != nil || statErr != nil || r.ID != id || r.Fixture != want {
			continue
		}
		out = append(out, scenario.SavedRecording{Ref: scenario.RecordingRef{Name: name, Digest: r.digest}, Saved: info.ModTime().Format("2006-01-02 15:04:05"), Frame: r.Frame, Step: r.Step, Tick: r.Tick, Failed: r.Failed})
	}
	slices.SortFunc(out, func(a, b scenario.SavedRecording) int {
		if a.Saved == b.Saved {
			return strings.Compare(a.Ref.Name, b.Ref.Name)
		}
		return strings.Compare(b.Saved, a.Saved)
	})
	return out, nil
}

func ReadRecording(project, engine string, ref scenario.RecordingRef) (Scenario, []byte, error) {
	if len(ref.Digest) != 2*sha256.Size {
		return Scenario{}, nil, errors.New("missing recording identity")
	}
	dir, err := diagnosticsDir(project)
	if err != nil {
		return Scenario{}, nil, err
	}
	defer dir.Close()
	f, err := openDiagnostic(dir, ref.Name)
	if err != nil {
		return Scenario{}, nil, err
	}
	defer f.Close()
	return readScenario(f, engine, ref.Digest)
}

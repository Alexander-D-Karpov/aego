package summary

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/project/scenario"
)

func TestScenarioArchiveSelection(t *testing.T) {
	root := t.TempDir()
	const id, engine = "radio-reward", "0.16.0"
	fixture := sha256.Sum256([]byte("radio"))
	load := func() []scenario.SavedRecording {
		t.Helper()
		list, err := ScenarioRecordings(root, engine, id, fixture)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	if len(load()) != 0 {
		t.Fatal("empty project")
	}
	save := func(id, version, data string, hash [32]byte) string {
		t.Helper()
		buf := []byte(data)
		rep := Scenario{ID: id, Engine: version, Fixture: fmt.Sprintf("%x", hash), Recording: fmt.Sprintf("%x", sha256.Sum256(buf)), Tick: 1<<53 + 1, Failed: true}
		zip, err := ReviewScenario(rep, buf)
		if err != nil {
			t.Fatal(err)
		}
		path, err := zip.Save(root)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := save(id, engine, "first", fixture)
	save("other", engine, "different test", fixture)
	save(id, "0.15.1", "older", fixture)
	save(id, engine, "changed", [32]byte{})
	dir := filepath.Dir(path)
	if err := os.WriteFile(filepath.Join(dir, "diagnostic-short.zip"), []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	list := load()
	if len(list) != 1 || list[0].Tick != 1<<53+1 || !list[0].Failed || list[0].Ref.Name != filepath.Base(path) {
		t.Fatalf("%+v", list)
	}
	ref := list[0].Ref
	if rep, b, err := ReadRecording(root, engine, ref); err != nil || string(b) != "first" || rep.ID != id {
		t.Fatal(rep, err)
	}
	for _, name := range []string{"../" + ref.Name, "diagnostic-../" + ref.Name, "diagnostic-..\\" + ref.Name} {
		if _, _, err := ReadRecording(root, engine, scenario.RecordingRef{Name: name, Digest: ref.Digest}); err == nil {
			t.Fatal(name)
		}
	}
	next := save(id, engine, "second", fixture)
	data, err := os.ReadFile(next)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadRecording(root, engine, ref); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("replaced report", err)
	}
}

func TestScenarioReportValidation(t *testing.T) {
	tape := []byte("example")
	digest := fmt.Sprintf("%x", sha256.Sum256(tape))
	preview, err := ReviewScenario(Scenario{ID: "radio-reward", Fixture: digest, Engine: "0.16.0-dev", Recording: digest}, tape)
	if err != nil {
		t.Fatal(err)
	}
	path, err := preview.Save(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadScenario(path, "0.16.1"); err == nil {
		t.Fatal("accepted different engine")
	}
	if r, _, err := ReadScenario(path, "0.16.0"); err != nil || r.ID != "radio-reward" {
		t.Fatal(r, err)
	}
	for _, input := range []struct {
		name string
		data []byte
	}{
		{"../input", tape},
		{"recording.aeinput", []byte("changed")},
		{"recording.aeinput", make([]byte, (64<<10)+1)},
	} {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		for _, a := range []struct {
			name string
			data []byte
		}{{"scenario.json", preview.data}, input} {
			w, err := z.Create(a.name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(a.data); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if _, _, err := ReadScenario(path, "0.16.0"); err == nil {
			t.Fatal("accepted malformed recording")
		}
	}
}

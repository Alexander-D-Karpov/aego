package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/project"
)

func TestLastSignalUIFixtures(t *testing.T) {
	p, err := project.Load(copyExample(t, "last-signal"))
	if err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if code := run.Tool(p, []string{"test"}, &out, &diagnostics); code != 0 {
		for _, line := range bytes.Split(diagnostics.Bytes(), []byte("\n")) {
			if len(line) > 0 && line[0] != '{' {
				t.Log(string(line))
			}
		}
		t.Fatalf("aego test exited %d", code)
	}
	for _, name := range []string{"decline", "history", "keys", "reading", "ru", "save"} {
		if !bytes.Contains(out.Bytes(), []byte("PASS "+name+".ui.json ")) {
			t.Errorf("missing UI walkthrough %q", name)
		}
	}
}

func TestGameUIScreenDiagnosticReplay(t *testing.T) {
	root := copyExample(t, "ui-coop")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile(filepath.Join("testdata", "ui", "blocked.ui.json"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := run.RunUIFixture(p, fixture, 12)
	if err == nil || first.Step != 2 || first.Seed != 1405 || len(first.Hits) == 0 || len(first.Focus) == 0 || len(first.Tree) == 0 || len(first.Receipts) == 0 {
		t.Fatalf("missing evidence step=%d hits=%d focus=%d tree=%d trace=%d err=%v", first.Step, len(first.Hits), len(first.Focus), len(first.Tree), len(first.Receipts), err)
	}
	details, _ := json.Marshal(first)
	if bytes.Contains(details, []byte("Call sign")) || bytes.Contains(details, []byte("Station settings")) {
		t.Fatal("dump contains widget text")
	}
	again, err := run.RunUIFixture(p, fixture, 12)
	if err == nil || !reflect.DeepEqual(first, again) {
		t.Fatal("failure did not repeat", err)
	}
	fixed := bytes.Replace(fixture, []byte(`"want":"true"`), []byte(`"want":"false"`), 1)
	if _, err = run.RunUIFixture(p, fixed, 12); err != nil {
		t.Fatal(err)
	}
	scenario, err := os.ReadFile(filepath.Join(root, "tests", "ui", "station.ui.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = run.RunUIFixture(p, scenario, 60); err != nil {
		t.Fatal(err)
	}
	pair, err := os.ReadFile(filepath.Join(root, "tests", "ui", "relay.ui.json"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := run.RunUIFixture(p, pair, 200)
	if err != nil || report.Layout != "vertical" || report.Owner != 0 || len(report.Seats) != 2 || report.Seats[1].Camera != "seat1" || report.Seats[0].Area.W != 640 || report.Seats[1].Area.W != 641 {
		t.Fatal(err, report.Seats)
	}
}

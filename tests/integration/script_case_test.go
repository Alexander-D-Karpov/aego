package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"go.akarpov.ru/aego/app/run"
)

type failedReport struct{}

func (failedReport) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

func TestScriptCaseReport(t *testing.T) {
	p := platformerProject(t)
	const file = "scripts/shared/shared_test.aes"
	invoke := func(ok bool, args ...string) *run.TestSuite {
		t.Helper()
		args = append([]string{"test", "--json", "--seed", "18446744073709551615", "--variant", "test"}, args...)
		var out, diag bytes.Buffer
		code := run.Tool(p, args, &out, &diag, combatModule{})
		var suite run.TestSuite
		if err := json.Unmarshal(out.Bytes(), &suite); err != nil || suite.Version != 1 || (code == 0) != ok || !ok && suite.Error == "" {
			t.Fatal(code, err, diag.String(), out.String())
		}
		return &suite
	}
	suite := invoke(true, "--file", file)
	if suite.Passed != 2 || suite.Failed != 0 || suite.Scripts.Seed != ^uint64(0) {
		t.Fatal(suite)
	}
	for _, test := range suite.Scripts.Results {
		one := invoke(true, "--case", test.Package+"."+test.Name)
		if one.Passed != 1 || one.Scripts.Results[0].Seed != test.Seed || one.Scripts.Results[0].File != file {
			t.Fatal(one)
		}
	}
	invoke(false, "-run", "does-not-exist")
	invoke(false, "--file", "missing_test.aes")
	invoke(false, "--case", "missing.TestToward")
	if code := run.Tool(p, []string{"test", "--file", file, "--json"}, failedReport{}, io.Discard, combatModule{}); code == 0 {
		t.Fatal("accepted a failed report write")
	}
}

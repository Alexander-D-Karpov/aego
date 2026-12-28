package run

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

// TestReply separates a finished native test run from a process that exits without returning from the tool.
type TestReply struct {
	Version int
	Code    int
	Output  []byte
}

const MaxTestOutput = 8 << 20

type testOutput struct {
	buf      bytes.Buffer
	overflow bool
}

func (w *testOutput) Write(p []byte) (int, error) {
	if w.overflow || len(p) > MaxTestOutput-w.buf.Len() {
		w.overflow = true
		return 0, errors.New("test output exceeds 8 MiB")
	}
	return w.buf.Write(p)
}

func testWorker(p *project.Project, args []string, stdout, stderr io.Writer, mods []sdk.Module) int {
	var b testOutput
	code := Tool(p, append([]string{"test"}, args...), &b, stderr, mods...)
	if b.overflow {
		fmt.Fprintln(stderr, "aego: test output exceeds 8 MiB")
		return 1
	}
	if err := json.NewEncoder(stdout).Encode(TestReply{Version: 1, Code: code, Output: b.buf.Bytes()}); err != nil {
		fmt.Fprintln(stderr, "aego: sending test results:", err)
		return 1
	}
	return code
}

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/project"
)

func nativeTests(p *project.Project, binary string, args []string, out, diag io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, append([]string{"--tool", "test-worker"}, args...)...)
	cmd.Dir = p.Root
	status, err := collectTests(ctx, cmd, out, diag)
	if err != nil {
		fmt.Fprintln(diag, "aego: test process:", err)
		return 1
	}
	return status
}

type testReplyBuffer struct{ buf bytes.Buffer }

func (b *testReplyBuffer) Write(p []byte) (int, error) {
	if len(p) > base64.StdEncoding.EncodedLen(run.MaxTestOutput)+256-b.buf.Len() {
		return 0, errors.New("oversized test reply")
	}
	return b.buf.Write(p)
}

func collectTests(ctx context.Context, cmd *exec.Cmd, out, diag io.Writer) (int, error) {
	var wire testReplyBuffer
	cmd.Stdout, cmd.Stderr = &wire, diag
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return 1, ctx.Err()
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() < 1 || exit.ExitCode() > 2 {
			return 1, err
		}
		code = exit.ExitCode()
	}
	var reply run.TestReply
	if json.Unmarshal(wire.buf.Bytes(), &reply) != nil || reply.Version != 1 || reply.Code != code || len(reply.Output) > run.MaxTestOutput || code == 0 && len(reply.Output) == 0 {
		return 1, fmt.Errorf("missing or inconsistent test report (exit %d)", code)
	}
	if n, err := out.Write(reply.Output); err != nil {
		return 1, err
	} else if n != len(reply.Output) {
		return 1, io.ErrShortWrite
	}
	return code, nil
}

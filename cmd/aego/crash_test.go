package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/crash"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/diagnostics"
	"go.akarpov.ru/aego/project/diagnostics/summary"
)

func TestCrashCLIAndAgent(t *testing.T) {
	dir := copyProject(t, "scriptreload")
	const secret = "SECRET_TEST_PRIVATE"
	folder, err := crash.Write(crash.Bundle{Root: dir, Kind: "fault", Code: "AES6002", Where: secret, Script: "scripts/" + secret + ".aes:19 " + secret + "\n", Panic: secret, Stack: []byte(secret)})
	if err != nil {
		t.Fatal(err)
	}
	run := func(success bool, dst any, args ...string) {
		t.Helper()
		code, b := captureStdout(t, func() int { return dispatch(append(append([]string{"crash"}, args...), "--project", dir)) })
		if (code == 0) != success || bytes.Contains(b, []byte(secret)) || dst != nil && json.Unmarshal(b, dst) != nil {
			t.Fatal(code, string(b))
		}
	}
	var provider struct{ System, Provider, Format string }
	run(true, &provider, "provider")
	if provider.System != runtime.GOOS || provider.Provider == "" {
		t.Fatal(provider)
	}
	var entries []summary.Entry
	run(true, &entries, "list")
	if len(entries) != 1 || entries[0].Code != "AES6002" || entries[0].Replay {
		t.Fatal(entries)
	}
	id := entries[0].ID
	var review summary.Review
	run(true, &review, "preview", id)
	var details struct{ Frames []struct{ Line int } }
	if review.ID != id || review.Bytes < 1 || json.Unmarshal(review.Summary, &details) != nil || len(details.Frames) != 1 || details.Frames[0].Line != 19 {
		t.Fatal(review, string(review.Summary))
	}
	game, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &agent.Session{Project: game}
	out, err := agent.Run(s, "crash.preview", agent.Args{"id": id})
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Value.(summary.Review); got.ID != id || got.Digest != review.Digest {
		t.Fatal(got)
	}
	if _, err := agent.Run(s, "crash.preview", agent.Args{"id": "../" + secret}); err == nil {
		t.Fatal("accepted path")
	}
	if _, ok := agent.Find("crash.remove"); ok {
		t.Fatal("unexpected remote deletion capability")
	}
	run(false, nil, "export", id, "bad")
	if _, err := os.Stat(filepath.Join(dir, ".aego/diagnostics")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var saved map[string]string
	run(true, &saved, "export", id, review.Digest)
	data, err := os.ReadFile(saved["path"])
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != review.Digest {
		t.Fatal(err)
	}
	r, err := diagnostics.Find(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "js" && r.Process != os.Getpid() {
		t.Fatal("missing local process identity")
	}
	for _, field := range []string{".pid", "pid", "process", "recording"} {
		if bytes.Contains(bytes.ToLower(review.Summary), []byte("\""+field+"\"")) {
			t.Fatal("private metadata in export", field)
		}
	}
	b, err := r.LocalSection(dir, "go.stack")
	if err != nil || string(b) != secret {
		t.Fatal(err)
	}
	if _, err := r.LocalSection(dir, "../project.aego"); err == nil {
		t.Fatal("arbitrary path")
	}
	var confirm map[string]string
	run(true, &confirm, "remove", id)
	if err := os.WriteFile(filepath.Join(folder, "go.stack"), []byte(strings.ToLower(secret)), 0600); err != nil {
		t.Fatal(err)
	}
	run(false, nil, "remove", id, confirm["confirmation"])
	if _, err := r.LocalSection(dir, "go.stack"); err == nil {
		t.Fatal("changed stack")
	}
	extra := filepath.Join(folder, "personal.txt")
	if err := os.WriteFile(extra, []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	run(false, nil, "remove", id)
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	run(true, &confirm, "remove", id)
	run(true, nil, "remove", id, confirm["confirmation"])
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := os.Stat(saved["path"]); err != nil {
		t.Fatal(err)
	}
}

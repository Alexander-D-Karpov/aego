package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/agentui/backend"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/editor/shell"
	"go.akarpov.ru/aego/project"
)

func TestProjectSettingsClients(t *testing.T) {
	for _, client := range []string{"cli", "mcp"} {
		t.Run(client, func(t *testing.T) { checkSettingsProxy(t, client) })
	}
}

func checkSettingsProxy(t *testing.T, client string) {
	t.Setenv("AEGO_LANG", "en")
	s, p := proxySession(t)
	if err := s.App.Context().Commands.Run(shell.CommandProxyConfirm); err != nil {
		t.Fatal(err)
	}
	addr, token, ok := agent.EditorProxy(p.Root)
	if !ok {
		t.Fatal("missing editor proxy")
	}
	http := backend.NewClient(addr, token)
	panel := s.App.Agent()
	st := s.Settings
	key := st.Key("display.frameLimit")
	if key == 0 || st.Key("audio.enabled") == 0 {
		t.Fatal("missing settings")
	}
	before := st.ProjectValues()[key]
	snapshot := func() []byte {
		t.Helper()
		data, err := os.ReadFile(p.FilePath())
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	saved := snapshot()
	rev := p.Revision()
	call := func(field, value, revision string, approve, wantProposal bool, failure string) agent.Output {
		t.Helper()
		verb := "get"
		args := map[string]any{"section": "defaults", "layer": "desktop"}
		flags := []string{"--json", "--layer", "desktop"}
		if value != "" {
			verb = "set"
			args["field"], args["value"], args["revision"] = field, value, revision
			flags = append(flags, field, value, "--revision", revision)
		}
		var raw []byte
		var callErr error
		var exit, decisions int
		var stdout, stderr bytes.Buffer
		background(t, s, func() {
			if client == "cli" {
				exit = agent.Main(p, append([]string{"project", verb, "defaults"}, flags...), &stdout, &stderr, agent.Options{})
				raw = stdout.Bytes()
			} else {
				raw, callErr = http.CallRaw("project_"+verb, args)
			}
		}, func() {
			for _, id := range panel.Pending() {
				decisions++
				panel.Decide(id, approve)
			}
		})
		if callErr != nil || stderr.Len() != 0 || (wantProposal && decisions != 1) || (!wantProposal && decisions != 0) {
			t.Fatalf("call: %v, stderr %s, decisions %d, reply %s", callErr, &stderr, decisions, raw)
		}
		var code errs.Code
		var reason string
		if client == "cli" {
			var res struct {
				Code  errs.Code
				Error string
			}
			if err := json.Unmarshal(raw, &res); err != nil || (failure != "" && exit != 1) || (failure == "" && exit != 0) {
				t.Fatalf("cli exit %d, %s: %v", exit, raw, err)
			}
			code, reason = res.Code, res.Error
		} else {
			var res struct {
				IsError           bool
				Meta              map[string]errs.Code `json:"_meta"`
				Content           []struct{ Text string }
				StructuredContent json.RawMessage
			}
			if err := json.Unmarshal(raw, &res); err != nil || res.IsError != (failure != "") || len(res.Content) != 1 {
				t.Fatalf("mcp %s: %v", raw, err)
			}
			if res.IsError {
				code, reason = res.Meta["go.akarpov.ru/errorCode"], res.Content[0].Text
			}
			raw = res.StructuredContent
		}
		if failure != "" {
			if !strings.Contains(reason, failure) || (failure == "changed" && (code != errs.RevisionConflict || !strings.Contains(reason, s.Project.Revision()))) {
				t.Fatalf("expected %q, got %s %q", failure, code, reason)
			}
			return agent.Output{}
		}
		var out agent.Output
		if err := json.Unmarshal(raw, &out); err != nil || !out.OK || out.Revision != s.Project.Revision() {
			t.Fatalf("output %s: %v", raw, err)
		}
		return out
	}
	const field = "display.frameLimit"
	read := call("", "", "", false, false, "")
	values, ok := read.Value.(map[string]any)
	if !ok || values[field] == nil || values["audio.enabled"] != nil || read.Revision != rev {
		t.Fatal("project settings visibility")
	}
	call("audio.enabled", "false", rev, false, false, "no editable project setting")
	t.Logf("settings client %s/read checked", client)
	call(field, "83", rev, false, true, "rejected")
	if !bytes.Equal(saved, snapshot()) || s.Project.Revision() != rev || st.ProjectValues()[key].I != before.I || lastStep(t, s) != "" {
		t.Fatal("rejected change updated history, disk or runtime")
	}
	t.Logf("settings client %s/cancel checked", client)
	write := call(field, "83", rev, true, true, "")
	saved = snapshot()
	reopened, err := project.Load(p.Root)
	if err != nil || write.Revision == rev || reopened.Revision() != write.Revision || st.ProjectValues()[key].I != 83 || len(write.Changes) != 1 || lastStep(t, s) == "" {
		t.Fatalf("write %v: %+v", err, write)
	}
	t.Logf("settings client %s/write checked", client)
	call(field, "86", rev, false, false, "changed")
	if !bytes.Equal(saved, snapshot()) || s.Project.Revision() != write.Revision || st.ProjectValues()[key].I != 83 || len(s.App.Context().Docs.Find(bridgeScene).History.Steps(nil)) != 1 {
		t.Fatal("stale proposal mutated document")
	}
	t.Logf("settings client %s/stale checked", client)
}

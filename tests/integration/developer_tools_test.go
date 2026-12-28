package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/agent/mcp"
	"go.akarpov.ru/aego/app/agentui/backend"
	"go.akarpov.ru/aego/app/edit/agentbridge"
	"go.akarpov.ru/aego/app/run"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/script/debugger"
)

func TestScriptStopThroughEditorBridge(t *testing.T) {
	e := bridgeSetup(t, agentbridge.Config{})
	file := "scripts/player/player.aes"
	raw, err := os.ReadFile(filepath.Join(e.root, file))
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(raw, []byte("motionPhase += dt"))
	if i < 0 {
		t.Fatal("missing player update")
	}
	line := bytes.Count(raw[:i], []byte("\n")) + 1
	d := e.s.Scripts.Debugger()
	d.Toggle(debugger.Position{File: file, Line: line})
	play := e.s.App.Play()
	if err := play.Start(e.doc); err != nil {
		t.Fatal(err)
	}
	defer play.Stop()
	for range 12 {
		if play.ScriptStopped() {
			break
		}
		play.Tick(1.0 / 60)
	}
	st := d.Stopped()
	if st == nil {
		t.Fatal("did not stop in Play")
	}
	call := func(name string, args map[string]any, failed bool) string {
		t.Helper()
		ev := results(e.turn(t, []backend.Step{{Tool: name, Args: args}, {Text: "done"}}, nil))
		if len(ev) != 1 || ev[0].Failed != failed {
			t.Fatalf("%s: %+v", name, ev)
		}
		return ev[0].Result
	}
	body := call("script_stack", map[string]any{}, false)
	var stack struct {
		Value struct {
			Session, Stop string
			Frames        []debugger.Location
		}
	}
	if err := json.Unmarshal([]byte(body), &stack); err != nil || len(stack.Value.Frames) == 0 || stack.Value.Frames[0].File != file || stack.Value.Frames[0].Line != line || stack.Value.Session == "" {
		t.Fatal(err, body)
	}
	w := map[string]any{"session": stack.Value.Session, "stop": stack.Value.Stop, "expression": "dt > 0"}
	if text := call("script_watch", w, false); !strings.Contains(text, "true") {
		t.Fatal(text)
	}
	w["session"] = "older"
	call("script_watch", w, true)
	w["session"], w["expression"] = stack.Value.Session, "self.Delete()"
	call("script_watch", w, true)
	if d.Stopped() != st {
		t.Fatal("inspection advanced the VM")
	}
	if err := d.Resume(st.ID, debugger.Over, 0, debugger.Position{}); err != nil {
		t.Fatal(err)
	}
	play.Tick(1.0 / 60)
	w["expression"] = "dt"
	call("script_watch", w, true)
	play.Stop()
	if d.Stopped() != nil || d.Running || d.Active() || d.Loaded() || !d.HasSymbols() || !d.Points[0].Bound || d.Points[0].Hits != 0 {
		t.Fatal("debugger retained the stopped world or dropped project symbols", d.Points)
	}
}

func TestScriptToolsOnDisk(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	kit, err := agent.NewKit(p, agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"code","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"script_points","arguments":{"file":"scripts/demo/reward.aes"}}}
`)
	if err := mcp.Serve(in, &out, mcp.Options{Kit: kit}); err != nil || !strings.Contains(out.String(), "Reward.FixedUpdate") {
		t.Fatal(err, out.String())
	}
	profile := func(args ...string) []byte {
		t.Helper()
		out.Reset()
		if code := run.Tool(p, append([]string{"profile", "--frames", "30"}, args...), &out, &diag); code != 0 || !json.Valid(out.Bytes()) {
			t.Fatal(code, diag.String(), out.String())
		}
		return bytes.Clone(out.Bytes())
	}
	capture := profile("--scenario", "single-reward", "--frames", "90")
	if !bytes.Contains(capture, []byte("Reward.FixedUpdate")) || !bytes.Contains(capture, []byte(`"seed":"73"`)) || !bytes.Contains(capture, []byte(`"fixture":"`)) {
		t.Fatal(string(capture))
	}
	b := profile()
	if !bytes.Contains(b, []byte("Pulse.Update")) || !bytes.Contains(b, []byte(`"host":true`)) {
		t.Fatal(string(b))
	}
	path := filepath.Join(t.TempDir(), "base.json")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	b = profile("--compare", path)
	if !bytes.Contains(b, []byte("deltaSelfNs")) {
		t.Fatal(string(b))
	}
	b = profile("--trace")
	if !bytes.Contains(b, []byte("traceEvents")) || bytes.Contains(b, []byte("Pulse.Update")) {
		t.Fatal("invalid trace or private labels")
	}
	if code := run.Tool(p, []string{"profile", "--frames", "30", "--scene", "scenes/reward.aescene", "--compare", path}, &out, &diag); code == 0 {
		t.Fatal("compared different scenes")
	}
	if code := run.Tool(p, []string{"profile", "--frames", "31", "--compare", path}, &out, &diag); code == 0 {
		t.Fatal("compared different frame counts")
	}
}

func TestScriptDebugProtocol(t *testing.T) {
	p, err := project.Load(copyExample(t, "scriptreload"))
	if err != nil {
		t.Fatal(err)
	}
	in, requests := io.Pipe()
	replies, out := io.Pipe()
	var diag bytes.Buffer
	done := make(chan int, 1)
	go func() {
		defer out.Close()
		defer in.Close()
		done <- run.ToolIO(p, []string{"debug", "--scene", "scenes/reward.aescene"}, in, out, &diag)
	}()
	defer requests.Close()
	defer replies.Close()
	timeout := time.AfterFunc(20*time.Second, func() { requests.Close(); replies.Close() })
	defer timeout.Stop()
	enc, dec := json.NewEncoder(requests), json.NewDecoder(replies)
	type response struct {
		Session, State, Tick, Error string
		Stack                       *debugger.Stack
		Result                      json.RawMessage
	}
	var ready response
	if err := dec.Decode(&ready); err != nil || ready.Session == "" || ready.State != "ready" {
		t.Fatal(err, ready)
	}
	cmd := func(op, stop string, args map[string]any, fail bool) response {
		t.Helper()
		if args == nil {
			args = map[string]any{}
		}
		if _, specified := args["session"]; !specified {
			args["session"] = ready.Session
		}
		args["op"], args["stop"] = op, stop
		if err := enc.Encode(args); err != nil {
			t.Fatal(err)
		}
		var r response
		if err := dec.Decode(&r); err != nil || r.Session != ready.Session || (r.Error != "") != fail || fail && r.Result != nil {
			t.Fatalf("%s: %v %+v", op, err, r)
		}
		return r
	}
	const file = "scripts/demo/reward.aes"
	cmd("continue", "", map[string]any{"session": "wrong"}, true)
	cmd("break", "", map[string]any{"file": file, "line": 9}, true)
	cmd("break", "", map[string]any{"file": file, "line": 11, "condition": "dt > 0", "every": "2"}, false)
	r := cmd("continue", "", map[string]any{"frames": 4}, false)
	if r.State != "stopped" || r.Tick != "2" || r.Stack == nil || len(r.Stack.Frames) == 0 || r.Stack.Frames[0].Line != 11 {
		t.Fatal(r)
	}
	stop := r.Stack.Stop
	cmd("continue", "", nil, true)
	cmd("watch", stop, map[string]any{"expression": "input.Pressed()"}, true)
	if got := cmd("watch", stop, map[string]any{"expression": "dt > 0"}, false); string(got.Result) != `"true"` {
		t.Fatal(got)
	}
	cmd("clear", stop, map[string]any{"file": file, "line": 8}, true)
	cmd("clear", stop, map[string]any{"file": file, "line": 11}, false)
	r = cmd("over", stop, nil, false)
	if r.Stack != nil || r.Tick != "2" || string(r.Result) != `"script call returned"` {
		t.Fatal("step escaped into a later frame", r, string(r.Result))
	}
	cmd("locals", stop, nil, true)
	r = cmd("pause", "", nil, false)
	if r.Stack == nil || r.Stack.Stop == stop {
		t.Fatal(r)
	}
	cmd("locals", stop, nil, true)
	cmd("filter", r.Stack.Stop, map[string]any{"filter": map[string]string{"kind": "function", "name": "Reward.FixedUpdate", "node": "0"}}, true)
	if node := r.Stack.Frames[0].Node; node != "" {
		filter := map[string]string{"kind": "function", "name": "Reward.FixedUpdate", "node": node}
		got := cmd("filter", r.Stack.Stop, map[string]any{"filter": filter}, false)
		if !bytes.Contains(got.Result, []byte(`"bound":true`)) {
			t.Fatal(string(got.Result))
		}
		r = cmd("continue", r.Stack.Stop, map[string]any{"frames": 3}, false)
		if r.Stack == nil || r.Stack.Reason != "function" || r.Stack.Frames[0].Node != node {
			t.Fatal(r)
		}
		cmd("filter", r.Stack.Stop, map[string]any{"filter": map[string]string{}}, false)
	} else {
		t.Fatal("missing stop owner")
	}
	cmd("close", r.Stack.Stop, nil, false)
	if code := <-done; code != 0 {
		t.Fatal(code, diag.String())
	}
}

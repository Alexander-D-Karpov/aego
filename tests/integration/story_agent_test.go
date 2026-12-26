package integration

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/agent/mcp"
	"go.akarpov.ru/aego/app/agentui/backend"
	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/app/edit/agentbridge"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/shell"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/dialogue/recording"
	"go.akarpov.ru/aego/project"
)

// Exercise both external command transports against the live document and the same proposal queue.
func checkStoryClients(t *testing.T, s *edit.Session, p *project.Project, file, edits string, snapshot func() string, source func() string, undo func()) {
	t.Helper()
	addr, token, ok := agent.EditorProxy(p.Root)
	if !ok {
		t.Fatal("no editor proxy")
	}
	if err := s.App.Context().Commands.Run(shell.CommandProxyConfirm); err != nil {
		t.Fatal(err)
	}
	panel := s.App.Agent()
	type frame struct {
		ID     int
		Result struct {
			IsError           bool
			StructuredContent json.RawMessage
			Content           []struct{ Text string }
			Tools             []struct {
				Name                      string
				InputSchema, OutputSchema map[string]any
			}
		}
	}
	relay := func(method string, params any, decide func()) frame {
		t.Helper()
		var in, out bytes.Buffer
		in.WriteString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"story-test","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
`)
		if err := json.NewEncoder(&in).Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": method, "params": params}); err != nil {
			t.Fatal(err)
		}
		var err error
		background(t, s, func() { err = mcp.Relay(&in, &out, addr, token) }, decide)
		if err != nil {
			t.Fatal(err)
		}
		decoder := json.NewDecoder(&out)
		for {
			var msg frame
			if err := decoder.Decode(&msg); err != nil {
				t.Fatalf("missing MCP %s result: %v", method, err)
			}
			if msg.ID == 2 {
				return msg
			}
		}
	}
	catalog := relay("tools/list", map[string]any{}, nil)
	schema := func(v any) string {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	seen := 0
	for _, tool := range catalog.Result.Tools {
		if !strings.HasPrefix(tool.Name, "story_") {
			continue
		}
		cmd, found := agent.Find("story." + strings.TrimPrefix(tool.Name, "story_"))
		if !found || cmd.Tool() != tool.Name || schema(cmd.Schema()) != schema(tool.InputSchema) || schema(cmd.ResultSchema()) != schema(tool.OutputSchema) {
			t.Fatalf("schema drift for %s", tool.Name)
		}
		seen++
	}
	for _, cmd := range agent.Commands() {
		if strings.HasPrefix(cmd.Name, "story.") {
			seen--
		}
	}
	if seen != 0 {
		t.Fatal("incomplete MCP story catalog")
	}
	for _, client := range []string{"CLI", "MCP"} {
		call := func(op, revision, mode string) string {
			t.Helper()
			approve := mode == "apply"
			decisions := 0
			decide := func() {
				for _, id := range panel.Pending() {
					decisions++
					panel.Decide(id, approve)
				}
			}
			var raw string
			var failed bool
			if client == "CLI" {
				args := []string{"story", op, file, "--json"}
				if op == "patch" {
					args = append(args, "--revision", revision, "--edits", edits)
				}
				if mode == "preview" {
					args = append(args, "--dry-run")
				}
				var out, stderr bytes.Buffer
				var code int
				background(t, s, func() { code = agent.Main(p, args, &out, &stderr, agent.Options{}) }, decide)
				raw = out.String()
				failed = code != 0
			} else {
				args := map[string]any{"file": file}
				if op == "patch" {
					args["revision"] = revision
					args["edits"] = edits
				}
				if mode == "preview" {
					args["dry-run"] = true
				}
				reply := relay("tools/call", map[string]any{"name": "story_" + op, "arguments": args}, decide)
				failed = reply.Result.IsError
				raw = string(reply.Result.StructuredContent)
				if failed && len(reply.Result.Content) > 0 {
					raw = reply.Result.Content[0].Text
				}
			}
			expected := 0
			if approve || mode == "reject" {
				expected = 1
			}
			if decisions != expected || failed != (mode == "reject" || mode == "stale") {
				t.Fatalf("%s %s decisions=%d error=%v: %.300s", client, mode, decisions, failed, raw)
			}
			if failed {
				if !strings.Contains(raw, map[string]string{"stale": "revision", "reject": "rejected"}[mode]) {
					t.Fatalf("unexpected %s failure: %.300s", client, raw)
				}
				return ""
			}
			var result struct {
				OK, DryRun bool
				Changes    []json.RawMessage
				Value      struct {
					Dirty                    bool
					Revision, Source, Origin string
				}
			}
			if json.Unmarshal([]byte(raw), &result) != nil || !result.OK || result.DryRun != (mode == "preview") || result.Value.Origin != "live" || !result.Value.Dirty || result.Value.Revision == "" {
				t.Fatalf("%s %s: %.420s", client, mode, raw)
			}
			if op == "get" && result.Value.Source != source() {
				t.Fatalf("%s returned stale contents", client)
			}
			if op == "patch" && len(result.Changes) != 4 {
				t.Fatalf("%s incomplete proposal: %.450s", client, raw)
			}
			return result.Value.Revision
		}
		baseline, first := source(), snapshot()
		if call("get", "", "read") != first || call("patch", first, "preview") != first {
			t.Fatalf("%s preview mismatch", client)
		}
		call("patch", first, "reject")
		if source() != baseline || snapshot() != first {
			t.Fatalf("%s rejection changed source", client)
		}
		applied := call("patch", first, "apply")
		changed := source()
		if applied == first || !strings.Contains(changed, "sendagain") || !strings.Contains(changed, "sequence=asset") || call("get", "", "read") != applied {
			t.Fatalf("%s partial change", client)
		}
		call("patch", first, "stale")
		if applied != snapshot() || changed != source() {
			t.Fatalf("%s overwrote concurrent changes", client)
		}
		undo()
		if source() != baseline || call("get", "", "read") != snapshot() {
			t.Fatalf("%s one undo did not recover the dirty source", client)
		}
	}
}

const rewardRoute = `{"answers":{"question":"open"},"ready":{"enter":true},"globals":{"coins":"7","rewardCount":"0"},"skipAt":"176400000","expect":{"rewardCount":"1","coins":"12","status":"\"Completed\""}}`
const restoreReward = `[{"op":"insert","source":"marker id=\"issue\" {at=423360000 order=1 kind=\"add\" target=\"rewardCount\" value=1 group=\"reward\" scope=\"attempt\" branch=\"open\" when=\"gateOpen\" equals=true}"}]`

// Check the expected final action as well as equality. Both branches can miss the same action.
func checkStoryFinalAction(t *testing.T, env *bridgeEnv, call func(string, map[string]any, bool) string) {
	t.Helper()
	const path = "assets/airlock.aesequence"
	ed := env.ctx
	score, err := ed.OpenAsset(assetAt(t, ed, path))
	if err != nil {
		t.Fatal(err)
	}
	original := readRel(t, ed, path)
	type state struct {
		Value struct {
			Revision, Origin string
			Dirty            bool
			Sequence         struct {
				Equal           bool
				Normal, Skipped struct{ Facts map[string]string }
				Unmet           []struct{ Key string }
			}
		}
	}
	invoke := func(tool string, a map[string]any) state {
		t.Helper()
		a["file"] = path
		var x state
		if raw := call("story_"+tool, a, false); json.Unmarshal([]byte(raw), &x) != nil || x.Value.Origin != "live" || x.Value.Revision == "" {
			t.Fatalf("%s missing live result: %.280s", tool, raw)
		}
		return x
	}
	preview := func(want bool) string {
		t.Helper()
		x := invoke("route", map[string]any{"route": rewardRoute}).Value
		seq := x.Sequence
		if !x.Dirty || !seq.Equal || seq.Normal.Facts["coins"] != "12" || seq.Skipped.Facts["coins"] != "12" || readRel(t, ed, path) != original {
			t.Fatalf("inconsistent live test %+v", x)
		}
		if want {
			if len(seq.Unmet) != 0 || seq.Normal.Facts["rewardCount"] != "1" || seq.Skipped.Facts["rewardCount"] != "1" {
				t.Fatal("missing reward", seq)
			}
		} else if len(seq.Unmet) != 1 || seq.Unmet[0].Key != "rewardCount" {
			t.Fatal("missing final action escaped detection", seq)
		}
		return x.Revision
	}
	at := invoke("get", map[string]any{}).Value.Revision
	invoke("patch", map[string]any{"edits": `[{"op":"remove","id":"issue"}]`, "revision": at})
	missing := preview(false)
	invoke("patch", map[string]any{"edits": restoreReward, "revision": missing})
	preview(true)
	if err := ed.UndoAsset(score); err != nil {
		t.Fatal(err)
	}
	preview(false)
	if err := ed.RedoAsset(score); err != nil {
		t.Fatal(err)
	}
	preview(true)
}

func TestStoryAgentRevisionAndSave(t *testing.T) {
	root := copyExample(t, "last-signal")
	p, err := project.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	s, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop(), OpenPath: bridgeScene, AgentBackend: &backend.Fake{}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Step()
	b, err := agentbridge.Start(s.AgentConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ed := s.App.Context()
	env := bridgeEnv{root: root, s: s, ctx: ed, b: b}
	const file = "assets/operator.aedialogue"
	const element = "sendagain"
	id := assetAt(t, ed, file)
	doc, err := ed.OpenAsset(id)
	if err != nil {
		t.Fatal(err)
	}
	original := readRel(t, ed, file)
	before := bytes.Replace([]byte(original), []byte("Incoming"), []byte("Working radio"), 1)
	if err := doc.Binding.ApplySource(doc.Source.Code.Rev(), before); err != nil {
		t.Fatal(err)
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for doc.WorkingPreview.Pending && time.Now().Before(deadline) {
			s.Step()
			time.Sleep(time.Millisecond)
		}
		if doc.WorkingPreview.Pending || doc.WorkingPreview.Error != "" {
			t.Fatalf("story preview after edit %d: %+v", doc.Source.Code.Rev(), doc.WorkingPreview)
		}
	}
	wait()
	call := func(tool string, args map[string]any, fail bool) string {
		t.Helper()
		if args["file"] == nil {
			args["file"] = file
		}
		events := results(env.turn(t, []backend.Step{{Tool: tool, Args: args}, {Text: "done"}}, env.approveAll))
		if len(events) != 1 {
			t.Fatalf("%s: %d tool results", tool, len(events))
		}
		if events[0].Failed != fail {
			t.Fatalf("%s failed=%t %.280s", tool, events[0].Failed, events[0].Result)
		}
		return events[0].Result
	}
	revision := func() string {
		t.Helper()
		text := call("story_get", map[string]any{}, false)
		var result struct {
			Value struct{ Revision, Origin string }
		}
		if json.Unmarshal([]byte(text), &result) != nil || result.Value.Origin != "live" || result.Value.Revision == "" || !strings.Contains(text, "Working radio") {
			t.Fatalf("missing live document: %.180s", text)
		}
		return result.Value.Revision
	}
	first := revision()
	const score = "assets/approach.aesequence"
	filmID := assetAt(t, ed, score)
	film, err := ed.OpenAsset(filmID)
	if err != nil {
		t.Fatal(err)
	}
	request := `sequence version=1 {
      duration=70560000 fps=30
      marker id="radio" {at=0 kind="request" target="incoming" dialogue=asset("` + id.String() + `")}
    }`
	if err := film.Binding.ApplySource(film.Source.Code.Rev(), []byte(request)); err != nil {
		t.Fatal(err)
	}
	link := `[{"op":"set","id":"request","field":"sequence","value":"asset(\"` + filmID.String() + `\")"}]`
	cycle := call("story_patch", map[string]any{"revision": first, "edits": link}, true)
	if !strings.Contains(cycle, "cyclic wait") || !strings.Contains(cycle, "radio") || revision() != first {
		t.Fatal("live wait cycle", cycle)
	}
	if err = ed.UndoAsset(film); err != nil {
		t.Fatal(err)
	}
	call("story_patch", map[string]any{"revision": first, "edits": link, "dry-run": true}, false)
	edits := `[
 {"op":"set","field":"variables","value":"[{name=\"online\" scope=\"global\" type=\"bool\" default=false}]"},
 {"op":"set","id":"request","field":"sequence","value":"asset(\"` + filmID.String() + `\")"},
 {"op":"remove","id":"later"},
 {"op":"insert","parent":"answer","source":"option id=\"sendagain\" { text=\"radio.accept\" enabled={var=\"online\" op=\"eq\" value=true} reason=\"radio.storm\" next={id=\"resend\" to=\"offline\"} }"}
 ]`
	checkStoryClients(t, s, p, file, edits, revision, func() string {
		if readRel(t, ed, file) != original || !doc.Dirty() {
			t.Fatal("external operation modified saved document")
		}
		return string(doc.Source.Code.Bytes())
	}, func() {
		if err := ed.UndoAsset(doc); err != nil {
			t.Fatal(err)
		}
		wait()
	})
	first = revision()
	call("story_patch", map[string]any{"revision": first, "edits": `[{"op":"remove","id":"active"}]`}, true)
	call("story_patch", map[string]any{"revision": first, "edits": edits, "dry-run": true}, false)
	if first != revision() {
		t.Fatal("preview mutated the document")
	}
	call("story_patch", map[string]any{"revision": first, "edits": edits}, false)
	wait()
	next := revision()
	if first == next || !bytes.Contains(doc.Source.Code.Bytes(), []byte(element)) || readRel(t, ed, file) != original {
		t.Fatal("batch did not apply to working source")
	}
	if msg := call("story_patch", map[string]any{"revision": first, "edits": edits}, true); !strings.Contains(msg, "revision") {
		t.Fatalf("stale: %s", msg)
	}
	if revision() != next {
		t.Fatal("stale proposal changed the document")
	}
	const route = `{"language":"ru","catalog":"assets/radio.aeloc","steps":[{"node":"power","edge":"listen"}]}`
	res := call("story_route", map[string]any{"route": route}, false)
	if !strings.Contains(res, "radio.storm") || !strings.Contains(res, `"Language":"ru"`) || !strings.Contains(res, `"Enabled":false`) {
		t.Fatalf("choice reason or translation missing: %.1550s", res)
	}

	checkStoryFinalAction(t, &env, call)
	if err = ed.UndoAsset(doc); err != nil {
		t.Fatal(err)
	}
	wait()
	if !bytes.Equal(doc.Source.Code.Bytes(), before) {
		t.Fatal("one Undo must preserve the earlier edit")
	}
	if err = ed.RedoAsset(doc); err != nil {
		t.Fatal(err)
	}
	wait()
	call("story_save", map[string]any{"revision": revision()}, false)
	if doc.Dirty() || !strings.Contains(readRel(t, ed, file), element) {
		t.Fatal("revision not saved")
	}
	if err = ed.Docs.CloseAsset(id, false); err != nil {
		t.Fatal(err)
	}
	doc, err = ed.OpenAsset(id)
	if err != nil || !bytes.Contains(doc.Source.Code.Bytes(), []byte(element)) {
		t.Fatal("reopen", err)
	}

	if !bytes.Equal(doc.Source.Code.Bytes(), []byte(readRel(t, ed, file))) {
		t.Fatal("reopened source differs from disk")
	}
	rev := revision()
	var out, errors bytes.Buffer
	var code int
	background(t, s, func() { code = agent.Main(p, []string{"story", "get", file, "--json"}, &out, &errors, agent.Options{}) }, nil)
	if code != 0 || !strings.Contains(out.String(), rev) || !strings.Contains(out.String(), element) {
		t.Fatalf("CLI revision %s missing: %.220s %.190s", rev, out.String(), errors.String())
	}
	addr, token, ok := agent.EditorProxy(p.Root)
	if !ok {
		t.Fatal("editor proxy missing")
	}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"story-test","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"story_get","arguments":{"file":"assets/operator.aedialogue"}}}
`)
	out.Reset()
	background(t, s, func() { err = mcp.Relay(in, &out, addr, token) }, nil)
	if err != nil || !strings.Contains(out.String(), rev) || !strings.Contains(out.String(), element) || strings.Contains(out.String(), `"isError":true`) {
		t.Fatalf("MCP: %v %.680s", err, out.String())
	}
}

func TestStoryEditingOnDisk(t *testing.T) {
	p, err := project.Load(copyExample(t, "last-signal"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := agent.Open(p, agent.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	type result struct {
		Bytes, Frames                                   int
		Video, Audio                                    string
		Scanned                                         bool
		Revision, Origin, Source, Text, CatalogRevision string
		Rows                                            []recording.Change
		Active                                          []json.RawMessage
		Dialogue                                        struct {
			Result   string
			Steps    int
			Coverage struct{ Nodes []string }
		}
		Sequence struct {
			Equal           bool
			Normal, Skipped struct{ Facts map[string]string }
			Unmet           []struct{ Key string }
		}
	}
	run := func(op string, a agent.Args, fail bool) result {
		t.Helper()
		name := "story." + op
		c, ok := agent.Find(name)
		if !ok || c.ResultSchema() == nil || c.Look.Icon == "" {
			t.Fatalf("missing command metadata for %s", name)
		}
		out, err := agent.Run(s, name, a)
		if fail {
			if err == nil && out.OK {
				t.Fatalf("unexpected success %s", name)
			}
			return result{}
		}
		if err != nil || !out.OK {
			t.Fatalf("%s: %v", name, err)
		}
		raw, err := json.Marshal(out.Value)
		if err != nil {
			t.Fatal(err)
		}
		var v result
		if json.Unmarshal(raw, &v) != nil || op != "create" && (v.Origin != "disk" && !(op == "video" && v.Origin == "prepared") || v.Revision == "") {
			t.Fatalf("invalid result %.280s", raw)
		}
		return v
	}
	const movie = "assets/archive.en.mkv"
	probe := run("video", agent.Args{"file": movie, "scan": true}, false)
	if !probe.Scanned || probe.Video != "MJPEG" || probe.Frames < 2 || probe.Bytes < 1 {
		t.Fatal(probe)
	}
	run("video", agent.Args{"file": movie, "budget": probe.Bytes - 1}, true)
	run("video", agent.Args{"file": movie, "budget": probe.Bytes}, false)
	const file = "assets/airlock.aesequence"
	get := func() result { return run("get", agent.Args{"file": file, "at": "70560000"}, false) }
	start := get()
	if len(start.Active) < 2 {
		t.Fatal("no shot and motion", len(start.Active))
	}
	patch := func(rev, edits string, dry, fail bool) result {
		t.Helper()
		return run("patch", agent.Args{"file": file, "revision": rev, "edits": edits, "dry-run": dry}, fail)
	}
	const shift = `[{"op":"move","id":"gate","delta":"-17640000"}]`
	patch(start.Revision, shift, true, false)
	patch(start.Revision, `[{"op":"move","id":"release","delta":"282240000"}]`, false, true)
	patch(start.Revision, `[{"op":"move","id":"release","delta":"9223372036854775807"}]`, false, true)
	if get().Revision != start.Revision {
		t.Fatal("failed shift changed the source")
	}
	shifted := patch(start.Revision, shift, false, false)
	if strings.Count(get().Source, "at=123480000") != 2 {
		t.Fatal("partial marker group shift")
	}
	patch(shifted.Revision, `[{"op":"move","id":"release","delta":"17640000"}]`, false, false)
	start = get()
	const edits = `[{"op":"split","id":"Station","at":"70560000","newId":"arrival"},{"op":"move","id":"Smile","delta":"1"},{"op":"remove","id":"issue"}]`
	patch(start.Revision, edits, true, false)
	if start.Revision != get().Revision {
		t.Fatal("preview wrote source")
	}
	patch(start.Revision, `[{"op":"remove","id":"issue"},{"op":"move","id":"Smile","delta":"-9223372036854775808"}]`, false, true)
	changed := patch(start.Revision, edits, false, false)
	if changed.Revision == start.Revision || !strings.Contains(get().Source, "arrival") {
		t.Fatal("no new clip")
	}
	patch(start.Revision, edits, false, true)
	const route = rewardRoute
	rehearse := func() result { return run("route", agent.Args{"file": file, "route": route}, false) }
	missing := rehearse().Sequence
	if !missing.Equal || len(missing.Unmet) != 1 || missing.Unmet[0].Key != "rewardCount" {
		t.Fatalf("missed identical faulty outcomes: %+v", missing)
	}
	patch(changed.Revision, restoreReward, false, false)
	done := rehearse().Sequence
	if !done.Equal || len(done.Unmet) != 0 || done.Normal.Facts["coins"] != "12" || done.Skipped.Facts["rewardCount"] != "1" {
		t.Fatalf("reward mismatch: %+v", done)
	}
	for _, bad := range []string{"null", "{}", `{"answers":{"question":"open"}}`, `{"skipAt":1}`, `{"unknown":1}`} {
		run("route", agent.Args{"file": file, "route": bad}, true)
	}
	const graph = "assets/operator.aedialogue"
	const catalog = "assets/radio.aeloc"
	sheet := run("sheet", agent.Args{"file": graph, "catalog": catalog, "format": "json"}, false)
	rows, err := recording.Decode([]byte(sheet.Text), ".json")
	if err != nil || sheet.CatalogRevision == "" {
		t.Fatal(sheet, err)
	}
	byTake := make(map[string]recording.Row)
	for _, row := range rows {
		if row.LineID != "power" {
			continue
		}
		id := row.Locale + "." + row.Take
		if _, exists := byTake[id]; exists {
			t.Fatal("duplicate take", id)
		}
		byTake[id] = row
	}
	for _, lang := range []string{"en", "ru"} {
		for _, take := range []string{"radio", "studio"} {
			row, ok := byTake[lang+"."+take]
			if !ok || row.Active != (take == "radio") || row.File != "power."+lang+"."+take+".wav" {
				t.Fatalf("%s %s: %+v", lang, take, row)
			}
		}
	}
	rows = []recording.Row{byTake["en.radio"], byTake["ru.radio"]}
	rows[0].Take = "pickup"
	rows[0].File = "incident.en.radio.wav"
	batch := agent.Args{"file": graph, "revision": sheet.Revision, "catalogRevision": sheet.CatalogRevision, "catalog": catalog, "folder": "assets/voice", "format": "json", "dry-run": true}
	stage := func(fail bool) result {
		t.Helper()
		data, err := recording.Encode(rows, ".json")
		if err != nil {
			t.Fatal(err)
		}
		batch["text"] = string(data)
		return run("recordings", batch, fail)
	}
	rows[1].Revision++
	var stale, add bool
	for _, row := range stage(false).Rows {
		stale = stale || row.Status == "stale"
		add = add || row.Status == "add"
	}
	if !stale || !add {
		t.Fatal("missing stale or new take")
	}
	batch["dry-run"] = false
	stage(true)
	rows[1].Revision--
	batch["catalogRevision"] = "stale"
	stage(true)
	batch["catalogRevision"] = sheet.CatalogRevision
	current := stage(false)
	stage(true)
	run("patch", agent.Args{"file": graph, "revision": current.Revision, "edits": `[
 {"op":"activate","id":"power","language":"en","take":"pickup"},
 {"op":"set","id":"power","field":"captions","value":"[{id=\"intro\" key=\"radio.request\" start=1 end=2000}]"},
 {"op":"shift","id":"power","cues":["intro"],"delta":"1024"}]`}, false)
	after := run("get", agent.Args{"file": graph}, false)
	doc, err := dialogue.Parse([]byte(after.Source), graph)
	if err != nil {
		t.Fatal(err)
	}
	take, _ := doc.Graph().ActiveTake("power", "en")
	other, _ := doc.Graph().ActiveTake("power", "ru")
	intro, ok := doc.Graph().Captions("power").Find("intro")
	if !ok || intro.Start != 1025 || intro.End != 3024 || take.ID != "pickup" || other.ID != "radio" {
		t.Fatal(intro, take, other)
	}
	run("patch", agent.Args{"file": graph, "revision": after.Revision, "edits": `[{"op":"shift","id":"power","cues":["intro"],"delta":"-1026"}]`}, true)
	const copyFile = "assets/backup.aedialogue"
	src := run("get", agent.Args{"file": "assets/operator.aedialogue"}, false).Source
	run("create", agent.Args{"file": copyFile, "source": src}, false)
	run("create", agent.Args{"file": copyFile, "source": src}, true)
	r := run("route", agent.Args{"file": copyFile, "route": `{"steps":[{"node":"power","edge":"listen"},{"node":"answer","edge":"latercall","option":"later"}]}`}, false).Dialogue
	if r.Result != "declined" || r.Steps != 2 || len(r.Coverage.Nodes) < 4 {
		t.Fatal(r)
	}
}

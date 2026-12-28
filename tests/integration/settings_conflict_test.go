package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/agent"
	"go.akarpov.ru/aego/app/agent/mcp"
	"go.akarpov.ru/aego/app/agentui/backend"
	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/app/edit/agentbridge"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

type settingsCall func(string, map[string]any, bool) string

func settingsClient(t *testing.T, p *project.Project, mods []sdk.Module, live bool) settingsCall {
	t.Helper()
	if live {
		s, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop()}, mods...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		s.Step()
		b, err := agentbridge.Start(s.AgentConfig())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { b.Close() })
		e := bridgeEnv{root: p.Root, s: s, ctx: s.App.Context(), b: b}
		return func(tool string, args map[string]any, failed bool) string {
			t.Helper()
			ev := results(e.turn(t, []backend.Step{{Tool: tool, Args: args}, {Text: "done"}}, e.approveAll))
			if len(ev) != 1 || ev[0].Failed != failed {
				t.Fatalf("%s: %+v", tool, ev)
			}
			return ev[0].Result
		}
	}
	kit, err := agent.NewKit(p, agent.Options{Mods: mods})
	if err != nil {
		t.Fatal(err)
	}
	server, err := mcp.ListenHTTP(mcp.Options{Kit: kit})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	client := backend.NewClient(server.URL, server.Token())
	return func(tool string, args map[string]any, failed bool) string {
		t.Helper()
		body, bad, err := client.Call(tool, args)
		if err != nil || bad != failed {
			t.Fatalf("%s %v %v %s", tool, err, bad, body)
		}
		return body
	}
}

func TestSettingsConflict(t *testing.T) {
	settingsVariants(t, checkSettingsConflict)
}

func checkSettingsConflict(t *testing.T, name string, current, extension, live bool) {
	doc, _ := settingsExample(t, current)
	file := doc.FilePath()
	load := func() *project.Project {
		doc, err := project.Load(doc.Root)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	field := "display.frameLimit"
	var mods []sdk.Module
	if extension {
		field = "relay.delay"
		mods = []sdk.Module{relayOptions{}}
	}
	first := settingsClient(t, doc, mods, live)
	second := first
	if !live {
		second = settingsClient(t, load(), mods, false)
	}
	read := func(call settingsCall) string {
		t.Helper()
		body := call("project_get", map[string]any{"section": "defaults", "layer": "web", "search": field}, false)
		var o agent.Output
		if err := json.Unmarshal([]byte(body), &o); err != nil || o.Revision == "" {
			t.Fatal(err, body)
		}
		return o.Revision
	}
	proposal := func(value string, rev string, preview bool) map[string]any {
		return map[string]any{"section": "defaults", "layer": "web", "field": field, "value": value, "revision": rev, "dry-run": preview}
	}
	a, b := read(first), read(second)
	if a != b || a != load().Revision() {
		t.Fatal(a, b)
	}
	first("project_set", proposal("45", a, true), false)
	second("project_set", proposal("56", b, true), false)
	if load().Revision() != a {
		t.Fatal("preview modified project")
	}
	first("project_set", proposal("45", a, false), false)
	saved, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	newer := load().Revision()
	if a == newer || !bytes.Contains(saved, []byte(field+"=45")) {
		t.Fatal("first write missing")
	}
	msg := second("project_set", proposal("56", b, false), true)
	same, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(saved, same) {
		t.Fatal("stale write overwrote first draft", err)
	}
	if !strings.Contains(msg, "45") || !strings.Contains(msg, field) || !strings.Contains(msg, newer) {
		t.Fatal("conflict lacks current value and revision", msg)
	}
	updated := read(second)
	if updated != newer {
		t.Fatal("stale read", updated, newer)
	}
	preview := second("project_set", proposal("56", updated, true), false)
	var out agent.Output
	if err := json.Unmarshal([]byte(preview), &out); err != nil || !out.DryRun || len(out.Changes) != 1 || out.Changes[0].Before != "45" || out.Changes[0].After != "56" || load().Revision() != updated {
		t.Fatal("wrong rebase preview", err, preview)
	}
	second("project_set", proposal("56", updated, false), false)
	p := load()
	final, ok := p.OverrideBlock("web").Field(field)
	if !ok || final.Int != 56 || p.Revision() == updated || read(first) != p.Revision() || p.Block("weather") == nil {
		t.Fatal("missing retry or unknown owner")
	}
	for _, action := range []string{"current", "stale", "conflict"} {
		t.Logf("revision %s/%s checked", name, action)
	}
}

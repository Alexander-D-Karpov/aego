package integration

import (
	"encoding/json"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/agentui/backend"
	"go.akarpov.ru/aego/app/edit/agentbridge"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/project"
)

func TestAgentDefaultsRevisionAndHistory(t *testing.T) {
	e := bridgeSetup(t, agentbridge.Config{})
	st := e.s.Settings
	key := st.Key("display.frameLimit")
	before, rev := st.ProjectValues(), e.s.Project.Revision()
	read := results(e.turn(t, []backend.Step{{Tool: "project_get", Args: map[string]any{"section": "defaults", "layer": "desktop"}}}, nil))
	var snapshot struct {
		Revision string
		Value    map[string]any
	}
	if len(read) != 1 || read[0].Failed || json.Unmarshal([]byte(read[0].Result), &snapshot) != nil ||
		snapshot.Revision != rev || snapshot.Value["display.frameLimit"] == nil || snapshot.Value["audio.enabled"] != nil {
		t.Fatal("unexpected editor project settings")
	}
	t.Log("settings client editor/read checked")
	step := backend.Step{Tool: "project_set", Args: map[string]any{"section": "defaults", "field": "display.frameLimit", "layer": "desktop", "value": "83", "revision": rev}}
	rejected := results(e.turn(t, []backend.Step{step}, func() {
		for _, proposal := range e.b.Pending() {
			e.b.Decide(proposal.ID, false)
		}
	}))
	if len(rejected) != 1 || !rejected[0].Failed || !strings.Contains(rejected[0].Result, "rejected") ||
		e.s.Project.Revision() != rev || st.ProjectValues()[key].I != before[key].I || len(e.doc.History.Steps(nil)) != 0 {
		t.Fatal("rejected editor proposal changed the project", rejected)
	}
	t.Log("settings client editor/cancel checked")
	rs := results(e.turn(t, []backend.Step{step}, e.approveAll))
	if len(rs) != 1 || rs[0].Failed || st.ProjectValues()[key].I != 83 {
		t.Fatalf("apply %+v value %v", rs, st.ProjectValues()[key])
	}
	applied := e.s.Project.Revision()
	rs = results(e.turn(t, []backend.Step{step}, e.approveAll))
	if len(rs) != 1 || !rs[0].Failed || !strings.Contains(rs[0].Result, string(errs.RevisionConflict)) || e.s.Project.Revision() != applied || len(e.doc.History.Steps(nil)) != 1 {
		t.Fatalf("stale %+v", rs)
	}
	t.Log("settings client editor/stale checked")
	if err := e.doc.History.Undo(); err != nil || st.ProjectValues()[key].I != before[key].I || rev != e.s.Project.Revision() {
		t.Fatal("undo", err)
	}
	if err := e.doc.History.Redo(); err != nil || st.ProjectValues()[key].I != 83 {
		t.Fatal("redo", err)
	}
	loaded, err := project.Load(e.root)
	if err != nil || loaded.Revision() != applied {
		t.Fatal(err)
	}
	t.Log("settings client editor/write checked")
}

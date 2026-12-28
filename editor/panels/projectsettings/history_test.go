package projectsettings_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/edit"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/editor/panels/projectsettings"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/module"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/sdk"
)

const section = "engine"

type rig struct {
	p        *projectsettings.Panel
	sec      *module.Section
	sections *module.Sections
	settings *settings.Store
}

func newRig(t *testing.T) rig {
	t.Helper()
	p, err := project.Create(t.TempDir(), "SettingsUndo", false)
	if err != nil {
		t.Fatal(err)
	}
	return openRig(t, p)
}

func openRig(t *testing.T, p *project.Project, mods ...sdk.Module) rig {
	t.Helper()
	s, err := edit.Open(p, edit.Config{Headless: true, NoWatch: true, Logger: log.Nop()}, mods...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.Step()
	pn, ok := s.App.Workspace().Panel(projectsettings.ID)
	if !ok {
		t.Fatal("no project settings panel")
	}
	sec, ok := s.Host.Sections.Desc(section)
	if !ok || sec.Type == nil {
		t.Fatal("no engine section")
	}
	return rig{p: pn.(*projectsettings.Panel), sec: sec, sections: s.Host.Sections, settings: s.Settings}
}

func (r rig) field() *schema.FieldDescriptor {
	for i := range r.sec.Type.Fields {
		if r.sec.Type.Fields[i].Name == "fixedHz" {
			return &r.sec.Type.Fields[i]
		}
	}
	panic("no fixedHz field")
}

func (r rig) hz() float64 {
	var v schema.Value
	r.field().Get(reflect.ValueOf(r.p.Draft(section)).UnsafePointer(), &v)
	return v.F
}

func (r rig) setHz(hz float64) {
	r.p.Edit(section, func(d any) { r.field().Set(reflect.ValueOf(d).UnsafePointer(), schema.Float64(hz)) })
}

func TestUnsavedOnlyWhenValuesDiffer(t *testing.T) {
	r := newRig(t)
	r.setHz(30)
	if r.p.Title() != "Project Settings *" {
		t.Fatal("a real change is not marked unsaved")
	}
	r.setHz(0)
	if r.p.Title() != "Project Settings" {
		t.Fatal("changing a value back still shows unsaved changes")
	}
}

func TestUndoRedoSettings(t *testing.T) {
	r := newRig(t)
	r.setHz(30)
	r.setHz(120)
	if !r.p.CanUndo() {
		t.Fatal("nothing to undo")
	}
	r.p.Undo()
	if r.hz() != 30 {
		t.Fatalf("undo gave %v, want 30", r.hz())
	}
	r.p.Undo()
	if r.hz() != 0 || r.p.Title() != "Project Settings" {
		t.Fatalf("second undo gave %v, title %q", r.hz(), r.p.Title())
	}
	r.p.Redo()
	if r.hz() != 30 {
		t.Fatalf("redo gave %v, want 30", r.hz())
	}
	r.setHz(60)
	if r.p.CanRedo() {
		t.Fatal("a new change must clear redo")
	}
}

// Exercise the registered section codec without introducing an editor-panel dependency on the concrete animation module.
func TestAnimationEventDraftUndoRedoAndValidation(t *testing.T) {
	r := newRig(t)
	const sectionID = "animation"
	block := &aetext.Node{Head: sectionID, Blocks: []*aetext.Node{{Head: "event", Label: "Land", Attrs: []aetext.Field{{Name: "payload", Value: aetext.Ident("float")}}}}}
	decoded, err := r.sections.Decode(sectionID, block)
	if err != nil {
		t.Fatal(err)
	}
	r.p.Edit(sectionID, func(d any) {
		destination := reflect.ValueOf(d).Elem().FieldByName("Events")
		destination.Set(reflect.AppendSlice(destination, reflect.ValueOf(decoded).Elem().FieldByName("Events")))
	})
	r.p.Edit(sectionID, func(d any) {
		reflect.ValueOf(d).Elem().FieldByName("Events").Index(0).FieldByName("Name").SetString("TouchDown")
	})
	check := func(name string) {
		t.Helper()
		node, err := r.sections.Encode(sectionID, r.p.Draft(sectionID))
		if err != nil {
			t.Fatal(err)
		}
		if len(node.Blocks) != 1 || node.Blocks[0].Label != name {
			t.Fatalf("section history did not preserve its event list: %s", aetext.Write(node))
		}
		payload, ok := node.Blocks[0].Attr("payload")
		if !ok || payload.Ident != "float" {
			t.Fatalf("section history lost the registered payload codec: %+v", payload)
		}
	}
	r.p.Undo()
	check("Land")
	r.p.Redo()
	check("TouchDown")
	block.Blocks[0].Attrs[0].Value = aetext.Ident("not-a-payload")
	if _, err := r.sections.Decode(sectionID, block); err == nil {
		t.Fatal("section codec accepted an unknown payload")
	}
}

func TestMixerSearchTargetsTheVisibleRow(t *testing.T) {
	const sectionID = "audio.mixer"
	r := newRig(t)
	bundle := i18n.Default()
	defer bundle.SetLanguage(bundle.Language())
	for _, tc := range []struct{ lang, volume, mute, routing string }{
		{i18n.English, "Music Volume", "Mute Music", "Mixer routing"},
		{i18n.Russian, "Громкость музыки", "Без музыки", "Маршрутизация звука"},
	} {
		bundle.SetLanguage(tc.lang)
		refs := make(map[string]projectsettings.Ref)
		for _, item := range r.p.Index() {
			if item.Page == sectionID {
				refs[item.Label] = item
			}
		}
		for _, label := range []string{tc.volume, tc.mute, tc.routing} {
			item, ok := refs[label]
			if !ok {
				t.Fatalf("%s: missing mixer search result %q", tc.lang, label)
			}
			wantField, wantTab := tc.volume, 1
			if label == tc.routing {
				wantField, wantTab = tc.routing, 0
			}
			r.p.FocusRef(item)
			if page, field, tab := r.p.FocusedField(); page != sectionID || field != wantField || tab != wantTab {
				t.Fatalf("%q focused %q field %q tab %d, want %q tab %d", label, page, field, tab, wantField, wantTab)
			}
		}
	}
}

func TestSettingsGroupFollowsProvider(t *testing.T) {
	r := newRig(t)
	bundle := i18n.Default()
	before := bundle.Language()
	defer bundle.SetLanguage(before)
	for _, tc := range []struct{ lang, want string }{{i18n.English, "Physics"}, {i18n.Russian, "Физика"}} {
		bundle.SetLanguage(tc.lang)
		found := 0
		for _, item := range r.p.Index() {
			if item.Page != "group/simulation" || item.Field != "" {
				continue
			}
			found++
			if item.Label != tc.want || !strings.Contains(item.Keywords, "Physics") || !strings.Contains(item.Keywords, "Физика") {
				t.Errorf("provider search in %s: %+v", tc.lang, item)
			}
		}
		if found != 1 {
			t.Errorf("found %d simulation groups", found)
		}
	}
}

func TestAnimationSettingsSearchUsesBothLanguages(t *testing.T) {
	r := newRig(t)
	bundle := i18n.Default()
	before := bundle.Language()
	defer bundle.SetLanguage(before)
	for _, lang := range []string{i18n.English, i18n.Russian} {
		bundle.SetLanguage(lang)
		seen := make(map[string]bool)
		for _, item := range r.p.Index() {
			if item.Page == "animation" {
				seen[item.Label] = true
			}
		}
		for _, label := range []string{"animation", "Animation Events", "События анимации", "Payload", "Данные"} {
			if !seen[label] {
				t.Errorf("language %s: animation settings search is missing %q", lang, label)
			}
		}
		if bundle.Language() != lang {
			t.Fatalf("index changed the active UI language: %s", bundle.Language())
		}
	}
}

func (r rig) persisted(t *testing.T) *project.Project {
	t.Helper()
	v, err := project.Load(filepath.Dir(r.p.FilePathTest()))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

type timingModule struct{}

func (timingModule) Info() sdk.ModuleInfo { return sdk.ModuleInfo{ID: "timing", Version: "1.0.0"} }
func (timingModule) Register(r *sdk.Registry) error {
	sdk.Setting(r, sdk.SettingDesc{ID: "timing.limit", Kind: sdk.SettingInt, Default: sdk.SettingIntValue(60), Title: "Frame limit", Category: "Timing", Flags: sdk.SettingProject})
	return nil
}

func TestApplyAllOwnersAndUndoTogether(t *testing.T) {
	for _, version := range []string{"legacy", "current"} {
		for _, provider := range []string{"builtin", "extension"} {
			for _, source := range []string{"disk", "live"} {
				name := version + "/" + provider + "/" + source
				t.Run(name, func(t *testing.T) {
					checkApplyOwners(t, name, version == "current", provider == "extension", source == "live")
				})
			}
		}
	}
}

func checkApplyOwners(t *testing.T, name string, current, extension, live bool) {
	doc, err := project.Create(t.TempDir(), "SettingsUndo", false)
	if err != nil {
		t.Fatal(err)
	}
	var mods []sdk.Module
	key := "display.frameLimit"
	if extension {
		mods = []sdk.Module{timingModule{}}
		key = "timing.limit"
	}
	if current {
		doc.Override("desktop", key, aetext.Int(75))
		doc.Override("web", key, aetext.Int(40))
		if err := doc.Save(); err != nil {
			t.Fatal(err)
		}
	}
	if !live {
		doc, err = project.Load(doc.Root)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := openRig(t, doc, mods...)
	k := r.settings.Key(key)
	initial := r.settings.Int(k)
	if k == 0 || current && initial != 75 {
		t.Fatal(key, initial)
	}
	old := r.persisted(t)
	original, err := os.ReadFile(r.p.FilePathTest())
	if err != nil {
		t.Fatal(err)
	}
	r.setHz(30)
	r.p.EditTitleTest("After")
	if err := r.p.EditDefaultTest("desktop", key, schema.Int64(90)); err != nil {
		t.Fatal(err)
	}
	var transitions []float64
	r.p.SetReconfigureTest(func() error {
		var v schema.Value
		cur, _ := r.sections.Get(section)
		r.field().Get(reflect.ValueOf(cur).UnsafePointer(), &v)
		transitions = append(transitions, v.F)
		want := initial
		if v.F == 30 {
			want = 90
		}
		if r.settings.Int(k) != want {
			t.Fatal("partial configuration", v.F, r.settings.Int(k))
		}
		if len(transitions) == 1 {
			return errors.New("cannot reconfigure")
		}
		return nil
	})
	// A competing write after editing must leave the live draft intact.
	if live {
		other := r.persisted(t)
		other.Window.Title = "Changed"
		if err := other.Save(); err != nil {
			t.Fatal(err)
		}
		if r.p.ApplyTest() == "" || r.hz() != 30 || r.settings.Int(k) != initial || r.persisted(t).Window.Title != "Changed" || len(transitions) != 0 {
			t.Fatal("lost competing edit or reconfigured a stale draft", transitions)
		}
		if err := os.WriteFile(r.p.FilePathTest(), original, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if msg := r.p.ApplyTest(); msg == "" || r.hz() != 30 || r.persisted(t).Revision() != old.Revision() || r.settings.Int(k) != initial || !reflect.DeepEqual(transitions, []float64{30, 0}) {
		t.Fatal(msg, r.hz(), transitions)
	}
	if msg := r.p.ApplyTest(); msg != "" {
		t.Fatal(msg)
	}
	after := r.persisted(t)
	if after.Window.Title != "After" || after.Block(section) == nil || r.hz() != 30 || r.settings.Int(k) != 90 {
		t.Fatal("missing settings after apply")
	}
	if v, ok := after.OverrideBlock("desktop").Field(key); !ok || v.Int != 90 {
		t.Fatal("missing limit", key)
	}
	r.p.Undo()
	if r.hz() != 0 || r.persisted(t).Revision() != old.Revision() || r.settings.Int(k) != initial || r.p.CanUndo() || !r.p.CanRedo() {
		t.Fatal("did not undo one whole apply")
	}
	r.p.Redo()
	if r.hz() != 30 || r.settings.Int(k) != 90 || r.persisted(t).Revision() != after.Revision() || !reflect.DeepEqual(transitions, []float64{30, 0, 30, 0, 30}) {
		t.Fatal("redo", transitions)
	}
	for _, action := range []string{"change", "undo", "redo"} {
		t.Logf("owners %s/%s checked", name, action)
	}
}

func TestSettingsConflictKeepsDraft(t *testing.T) {
	r := newRig(t)
	r.setHz(30)
	other := r.persisted(t)
	other.Window.Title = "External edit"
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	if msg := r.p.ApplyTest(); msg == "" || r.hz() != 30 || r.persisted(t).Revision() != other.Revision() {
		t.Fatal("overwrote another draft", msg)
	}
	r.p.Undo()
	if r.hz() != 0 {
		t.Fatal("lost draft history")
	}
}
func TestSettingsUndoChecksSourceBytes(t *testing.T) {
	r := newRig(t)
	r.setHz(30)
	if msg := r.p.ApplyTest(); msg != "" {
		t.Fatal(msg)
	}
	file := r.p.FilePathTest()
	edit := append(r.persisted(t).Encode(), '\n')
	if err := os.WriteFile(file, edit, 0600); err != nil {
		t.Fatal(err)
	}
	r.p.Undo()
	if data, err := os.ReadFile(file); err != nil || string(data) != string(edit) || !r.p.CanUndo() || r.hz() != 30 {
		t.Fatal("overwrote outside change or moved the history cursor")
	}
}

func TestReviewBeforeApply(t *testing.T) {
	r := newRig(t)
	r.setHz(77)
	r.p.EditTitleTest("Review only")
	path := r.p.FilePathTest()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var preview []byte
	err = r.p.ReviewTest(func(before, after []byte) {
		if !bytes.Equal(raw, before) {
			t.Error("review lost source text")
		}
		preview = after
	})
	if err != nil || !bytes.Contains(preview, []byte("Review only")) || !bytes.Contains(preview, []byte("77")) {
		t.Fatal(err, string(preview))
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, raw) {
		t.Fatal("review wrote source", err)
	}
	if msg := r.p.ApplyTest(); msg != "" {
		t.Fatal(msg)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, preview) {
		t.Fatal("review differs from applied settings", err, string(b))
	}
	if err := os.WriteFile(path, append(preview, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	if err := r.p.ReviewTest(func([]byte, []byte) { t.Fatal("published stale review") }); !errors.Is(err, project.ErrChanged) {
		t.Fatal("external edit", err)
	}
}

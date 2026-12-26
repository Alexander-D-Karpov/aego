package narrative

import (
	"slices"
	"testing"

	access "go.akarpov.ru/aego/contracts/accessibility"
	"go.akarpov.ru/aego/contracts/localization"
	"go.akarpov.ru/aego/contracts/scriptevents"
	"go.akarpov.ru/aego/contracts/voiceover"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/engine/schema"
	"go.akarpov.ru/aego/format/dialogue"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/scene"
	"go.akarpov.ru/aego/script/vm"
)

type voiceLog struct {
	clips         []uint64
	stopped       []voiceover.Handle
	refused       uint64
	readings      []string
	cancelled     int
	presentations int
}

func (v *voiceLog) StartVoice(id ids.AssetID) voiceover.Handle {
	if id.Lo == v.refused {
		return 0
	}
	v.clips = append(v.clips, id.Lo)
	return voiceover.Handle(len(v.clips))
}
func (v *voiceLog) StopVoice(id voiceover.Handle)         { v.stopped = append(v.stopped, id) }
func (v *voiceLog) VoicePlaying(id voiceover.Handle) bool { return !slices.Contains(v.stopped, id) }
func (v *voiceLog) ReadLine(i int, language, text string) bool {
	v.readings = append(v.readings, language+" "+text)
	return true
}
func (v *voiceLog) EndLine(i int) { v.cancelled++ }

func (v *voiceLog) Emit(scene.NodeHandle, scriptevents.EventID, []vm.Value) { v.presentations++ }
func (*voiceLog) Flush()                                                    {}
func (*voiceLog) Intern(string) vm.Value                                    { return vm.Value{} }

func TestVoiceLanguageTransferAndRestore(t *testing.T) {
	d, err := dialogue.Parse([]byte(`dialogue version=1 {
 entry id="start" {name="start" next={id="first" to="a"}}
 speakers=[{id="mira" name="radio.operator" portraits=[{emotion="neutral" sprite=asset("15000000000000000000000000000001")},{emotion="alert" sprite=asset("15000000000000000000000000000002")}]}]
 line id="a" {text="radio.hail" speaker="mira" expressions=[{at=1176000 emotion="alert"}] captions=[
 {id="intro" key="radio.hello" start=0 end=1176000},
 {id="outro" key="radio.bye" start=1176000 end=3528000}] next={id="second" to="b"} takes=[
 {id="studio" language="ru" clip=asset("00100000000000000000000000000001") revision=1 active=true},
 {id="studio" language="en" clip=asset("00100000000000000000000000000002") revision=1 active=true}]}
 line id="b" {text="radio.hail" next={id="finish" to="out"} takes=[
 {id="studio" language="en" clip=asset("00100000000000000000000000000003") revision=1 active=true}]}
 end id="out" {result="ok"}
 }`), "booth")
	if err != nil {
		t.Fatal(err)
	}
	tab := locales.Table{Version: 1, Default: "en", Languages: []locales.Language{{Tag: "en"}, {Tag: "ru"}}, Entries: []locales.Entry{{ID: ids.NewNodeID().String(), Domain: "radio", Name: "hail", Translations: map[string]locales.Translation{
		"en": {State: locales.Ready, Source: 1, Revision: 1, Forms: map[string]string{"other": "Hello"}},
		"ru": {State: locales.Ready, Source: 1, Revision: 1, Forms: map[string]string{"other": "Привет"}},
	}}}}
	data, err := tab.Write()
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := locales.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	tr := new(i18n.Game)
	req := tr.Begin(i18n.NewGameCatalog(catalog), "ru", nil, locales.Pseudo{})
	start, err := req.Prepare(nil)
	if err != nil || !tr.Publish(req, start) {
		t.Fatal(err)
	}
	w := engine.NewWorld("operator")
	log := new(voiceLog)
	w.SetView(localization.ServiceID, tr)
	w.SetView(voiceover.ServiceID, log)
	w.SetView(access.LineService, log)
	w.SetView(scriptevents.ServiceID, log)
	sc := scene.New(scene.NewTypes(schema.NewRegistry()), nil, scene.Options{})
	owner := sc.Create(sc.Root(), "operator")
	sc.Flush()
	sc.UpdateTransforms()
	s := &Service{world: w, sc: sc, module: New(), runs: 1, tokens: 1}
	r, err := d.Graph().Start("start", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	s.sessions[0] = session{owner: owner, graph: d.Graph(), run: r, token: 1}
	s.publish()
	if !s.Voiced(0) || s.VoiceLanguage(owner, 1) != "ru" || len(log.readings) != 0 {
		t.Fatal(log)
	}
	snap := s.Capture(nil)
	change := func(tag string) {
		t.Helper()
		if err := tr.Change(tag, nil, locales.Pseudo{}, nil); err != nil {
			t.Fatal(err)
		}
		s.publish()
	}
	caption := func(player int, id, key string) {
		t.Helper()
		x := &s.sessions[player]
		p, _ := x.run.SpeakerAt(s.presentationTick(x))
		if (p.Emotion == "alert") != (id == "outro") {
			t.Fatalf("expression out of sync with %s: %s", id, p.Emotion)
		}
		c, ok := s.CurrentCaption(player, false)
		if !ok || c.ID != id || c.Key != key {
			t.Fatalf("caption %+v, want %s %s", c, id, key)
		}
	}
	checkProfile := func(player int, language string) {
		t.Helper()
		lines := s.Profile().Dialogues
		if len(lines) != 1 || lines[0].Player != player || lines[0].Step != r.Ticket().Step || lines[0].Node != r.Node() || lines[0].VoiceLanguage != language {
			t.Fatalf("active line after transfer/locale change: %+v", lines)
		}
	}
	checkProfile(0, "ru")
	caption(0, "outro", "radio.bye")
	change("en")
	checkProfile(0, "ru")
	caption(0, "outro", "radio.hail")
	if len(log.clips) != 1 || tr.Translate("radio.hail", nil).Text != "Hello" || s.VoiceLanguage(owner, 1) != "ru" {
		t.Fatal(log)
	}
	if !s.Transfer(owner, 1, 1, 0, 1) {
		t.Fatal("transfer")
	}
	s.publish()
	if s.Voiced(0) || !s.Voiced(1) || len(log.clips) != 1 || s.RestartVoice(owner, 1, 1, 0) {
		t.Fatal(log)
	}
	if !s.RestartVoice(owner, 1, 2, 1) || !slices.Equal(log.stopped, []voiceover.Handle{1}) || s.VoiceLanguage(owner, 1) != "en" {
		t.Fatal(log)
	}
	checkProfile(1, "en")
	caption(1, "intro", "radio.hello")
	s.publish()
	caption(1, "outro", "radio.bye")
	x := &s.sessions[1]
	if x.lineTicks != 3 || x.token != 2 || log.presentations != 1 {
		t.Fatal("replaying a take modified the conversation clock or token")
	}
	if !s.respond(x, 2, 1, "advance", "", true) {
		t.Fatal("advance")
	}
	s.publish()
	if !slices.Equal(log.clips, []uint64{1, 2, 3}) || s.VoiceLanguage(owner, 1) != "en" {
		t.Fatal(log)
	}
	change("ru")
	if !s.RestartVoice(owner, 1, x.token, 1) || s.VoiceLanguage(owner, 1) != "en" {
		t.Fatal("fallback", log)
	}
	log.refused = 3
	if !s.RestartVoice(owner, 1, x.token, 1) || !slices.Equal(log.readings, []string{"ru Привет"}) || s.Voiced(1) {
		t.Fatal(log)
	}
	s.Restore(snap)
	s.publish()
	if len(log.clips) != 4 || log.cancelled != 1 || len(log.readings) != 1 || s.Voiced(0) {
		t.Fatal("played again after seek", log)
	}
	w.SetReplaying(true)
	if s.RestartVoice(owner, 1, 1, 0) {
		t.Fatal("reader active while replaying")
	}
	w.SetReplaying(false)
	if !s.RestartVoice(owner, 1, 1, 0) || !s.respond(&s.sessions[0], 1, 0, "cancel", "", true) || s.Voiced(0) || !slices.Equal(log.stopped, []voiceover.Handle{1, 2, 3, 4, 5}) {
		t.Fatal(log)
	}
}

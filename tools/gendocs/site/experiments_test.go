package site

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"testing"
)

func TestExperimentSelector(t *testing.T) {
	var demo DemoInfo
	err := json.Unmarshal([]byte(`{"componentID":"demo.C","warmupFrames":7,"actions":[
        {"id":"set-mask","setup":[{"field":"demo.C.Enabled","value":true}],
        "field":"demo.C.Mask","value":9223372036854775807,"inputs":[{"frames":3,"keys":["A"]}],
        "keys":["D"],"frames":2,"expected":[{"observable":"demo.C.Position","value":123456}]},
        {"id":"set-label","field":"demo.C.Label","value":"<b>&","expected":[{"observable":"demo.C.Label"}]}
    ]}`), &demo)
	if err != nil {
		t.Fatal(err)
	}
	for lang, title := range map[string]string{"en": "Run from start", "ru": "Запустить с начала"} {
		b := builder{lang: lang}
		var buf strings.Builder
		b.experiments(&buf, &demo)
		s := buf.String()
		if !strings.Contains(s, title) || !strings.Contains(s, "A → D") || strings.Contains(s, "<b>") || strings.Contains(s, "123456") {
			t.Fatalf("%s: unexpected selector %s", lang, s)
		}
		options := regexp.MustCompile(`<option data-action="([^"]+)" value="([^"]+)"`).FindAllStringSubmatch(s, -1)
		if len(options) != 2 || options[0][1] != "set-mask" || options[1][1] != "set-label" {
			t.Fatal(s)
		}
		var e experiment
		if err := json.Unmarshal([]byte(html.UnescapeString(options[0][2])), &e); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(e.Edit, `"value":9223372036854775807`) || len(e.Setup) != 1 || !strings.Contains(e.Setup[0], `"field":"Enabled"`) || len(e.Fields) != 1 || e.Fields[0] != "demo.C.Position" {
			t.Fatalf("unexpected edit %+v", e)
		}
		if len(e.Inputs) != 3 || e.Inputs[0].Frames != 7 || len(e.Inputs[0].Keys) != 0 || e.Inputs[1].Frames != 3 || e.Inputs[2].Frames != 2 {
			t.Fatal(e.Inputs)
		}
	}
}

func TestExperimentTitlesAndFilters(t *testing.T) {
	var demo DemoInfo
	if err := json.Unmarshal([]byte(`{"componentID":"demo.C","actions":[
 {"id":"burst","title":{"en":"Fire <24> sparks","ru":"Залп <24> искр"},"keys":["B"],"expected":[{"observable":"demo.C.Count"}]},
 {"id":"edit-rate","field":"demo.C.Rate","value":10,"expected":[{"observable":"demo.C.Rate"}]}
 ]}`), &demo); err != nil {
		t.Fatal(err)
	}
	for lang, title := range map[string]string{"": "Fire &lt;24&gt; sparks", "ru": "Залп &lt;24&gt; искр"} {
		var buf strings.Builder
		(&builder{lang: lang}).experiments(&buf, &demo)
		for _, want := range []string{title + " · B", `data-kind="action" data-featured="true"`, `data-kind="field" data-featured="false"`, "Rate = 10"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("%q missing %q in %s", lang, want, buf.String())
			}
		}
	}
}

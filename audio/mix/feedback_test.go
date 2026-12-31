package mix

import (
	_ "embed"
	"encoding/json"
	"strings"
	"testing"
)

//go:embed testdata/feedback.json
var feedbackBuses []byte

func TestSendFeedback(t *testing.T) {
	var buses []BusDesc
	if err := json.Unmarshal(feedbackBuses, &buses); err != nil {
		t.Fatal(err)
	}
	if m, err := New(Config{SampleRate: 48000, Buses: buses}); m != nil || err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatal("accepted feedback", err)
	}
	buses[2].Sends = nil
	if _, err := New(Config{SampleRate: 48000, Buses: buses}); err != nil {
		t.Fatal(err)
	}
}

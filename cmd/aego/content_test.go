//go:build !js

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/export/content"
)

func TestContentFetchProgress(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	var events bytes.Buffer
	revision := strings.Repeat("e", 64)
	_, err := fetchContent(t.Context(), srv.URL, t.TempDir(), revision, content.DefaultQuota, &events)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatal(err)
	}
	var state content.Progress
	for _, line := range bytes.Split(bytes.TrimSpace(events.Bytes()), []byte("\n")) {
		if err := json.Unmarshal(line, &state); err != nil || state.Verified != 0 || state.Consumers != 1 {
			t.Fatal(string(line), err)
		}
	}
	if state.Phase != content.Failed {
		t.Fatal(state)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fetchContent(ctx, srv.URL, t.TempDir(), revision, content.DefaultQuota, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

package summary

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"go.akarpov.ru/aego/core/stats"
)

type Scenario struct {
	digest                         string
	Version                        int
	Engine, ID, Fixture, Recording string
	Step, Frame                    int
	Tick                           uint64 `json:",string"`
	Failed                         bool
}

// ReviewScenario stores only the recording and the bounded location of the test result.
func ReviewScenario(report Scenario, recording []byte) (Archive, error) {
	if len(recording) == 0 || len(recording) > 64<<10 || report.Recording != fmt.Sprintf("%x", sha256.Sum256(recording)) || report.ID == "" || len(report.ID) > 96 || len(report.Fixture) != 64 {
		return Archive{}, errors.New("invalid scenario recording")
	}
	report.Version = 1
	report.Engine = stats.Version(report.Engine)
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return Archive{}, err
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, part := range []struct {
		name string
		data []byte
	}{{"scenario.json", data}, {"recording.aeinput", recording}} {
		w, err := z.Create(part.name)
		if err != nil {
			return Archive{}, err
		}
		if _, err = w.Write(part.data); err != nil {
			return Archive{}, err
		}
	}
	if err = z.Close(); err != nil {
		return Archive{}, err
	}
	return Archive{data: data, archive: b.Bytes()}, nil
}

// ReadScenario reads a single bounded document without extracting paths from the ZIP.
func ReadScenario(path, engine string) (Scenario, []byte, error) {
	var report Scenario
	f, err := os.Open(path)
	if err != nil {
		return report, nil, err
	}
	defer f.Close()
	return readScenario(f, engine, "")
}

func readScenario(f *os.File, engine, expected string) (Scenario, []byte, error) {
	var report Scenario
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 96<<10 {
		return report, nil, errors.New("expected a scenario report up to 96 KiB")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 96<<10+1))
	if err != nil || len(raw) > 96<<10 {
		return report, nil, errors.New("invalid scenario ZIP")
	}
	report.digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	if expected != "" && report.digest != expected {
		return report, nil, errors.New("scenario report changed after selection")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) != 2 {
		return report, nil, errors.New("expected scenario.json and recording.aeinput")
	}
	parts := [2][]byte{}
	for i, name := range []string{"scenario.json", "recording.aeinput"} {
		part := z.File[i]
		limit := []int64{4096, 64 << 10}[i]
		if part.Name != name || part.UncompressedSize64 > uint64(limit) || !part.Mode().IsRegular() {
			return report, nil, errors.New("unexpected scenario attachment")
		}
		r, err := part.Open()
		if err != nil {
			return report, nil, err
		}
		parts[i], err = io.ReadAll(io.LimitReader(r, limit+1))
		r.Close()
		if err != nil || int64(len(parts[i])) > limit {
			return report, nil, errors.New("corrupt scenario attachment")
		}
	}
	if json.Unmarshal(parts[0], &report) != nil || report.Version != 1 || report.Engine == "unknown" || report.Engine != stats.Version(engine) || strings.TrimSpace(report.ID) == "" {
		return report, nil, errors.New("incompatible scenario report or engine version")
	}
	preview, err := ReviewScenario(report, parts[1])
	if err != nil || !bytes.Equal(parts[0], preview.data) {
		return report, nil, errors.New("scenario metadata or recording differs")
	}
	return report, parts[1], nil
}

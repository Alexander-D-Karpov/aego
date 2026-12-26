package main

import (
	"bytes"
	"os"
	"testing"

	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/format/locales"
	"go.akarpov.ru/aego/format/matroska"
)

func TestStationClips(t *testing.T) {
	t.Chdir("../../..")
	data, err := os.ReadFile(root + "/radio.aeloc")
	if err != nil {
		t.Fatal(err)
	}
	table, err := locales.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	catalog := i18n.NewGameCatalog(table)
	base, err := ids.ParseAssetID("1529ebb1b87f47ef9a223f479723fc71")
	if err != nil {
		t.Fatal(err)
	}
	voice, err := ids.ParseAssetID("15a10000000000000000000000000005")
	if err != nil {
		t.Fatal(err)
	}
	if len(table.Resources) != 4 || asset.LocaleResourceKind("video", asset.ArtAudio) || asset.LocaleResourceKind("voice", asset.ArtVideo) {
		t.Fatal(table.Resources)
	}
	var previous []int16
	for _, lang := range []string{"en", "ru"} {
		choice, err := catalog.Select(lang, nil, locales.Pseudo{}, func(_ ids.AssetID, kind string) bool {
			return asset.LocaleResourceKind(kind, asset.ArtVideo) || asset.LocaleResourceKind(kind, asset.ArtAudio)
		})
		if err != nil {
			t.Fatal(err)
		}
		spoken, err := os.ReadFile(root + "/voice/incident." + lang + ".radio.wav.meta")
		if err != nil || !bytes.Contains(spoken, []byte(choice.Media(voice).String())) {
			t.Fatal(lang, err, "wrong radio voice")
		}
		src := root + "/archive." + lang + ".mkv"
		meta, err := os.ReadFile(src + ".meta")
		if err != nil || !bytes.Contains(meta, []byte(choice.Media(base).String())) {
			t.Fatal(lang, err, "wrong movie")
		}
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		movie, err := matroska.Open(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		if movie.Frames() != frames || movie.Duration() != 3*matroska.Second || movie.Samples() != rate*3 {
			t.Fatal(lang, "duration mismatch")
		}
		for _, tc := range []struct {
			frame       int
			left, right bool
		}{{0, true, true}, {37, false, true}, {62, false, false}} {
			img, err := movie.Decode(tc.frame)
			if err != nil {
				t.Fatal(err)
			}
			lit := func(x, y int) bool { r, _, b, _ := img.At(x, y).RGBA(); return int(r)-int(b) > 12000 }
			if lit(95, 64) != tc.left || lit(160, 93) != tc.right {
				t.Fatal(lang, tc.frame, "incorrect relay state")
			}
		}
		pcm := make([]int16, rate*3)
		n, err := movie.ReadPCM(pcm, 0)
		if err != nil || n != len(pcm) {
			t.Fatal(lang, n, err)
		}
		var peak int16
		var changed int
		for i, v := range pcm {
			peak = max(peak, v)
			if previous != nil && previous[i] != v {
				changed++
			}
		}
		if peak < 1000 || previous != nil && changed < rate {
			t.Fatal("missing or repeated voice", lang, peak, changed)
		}
		previous = pcm
	}
	for _, missing := range []string{"video", "voice"} {
		if _, err := catalog.Select("ru", nil, locales.Pseudo{}, func(id ids.AssetID, kind string) bool {
			return kind != missing || id == base || id == voice
		}); err == nil {
			t.Fatal("missing required translation accepted", missing)
		}
	}
}

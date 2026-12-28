//go:build !aego_runtime && !aego_playground

package res

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestModuleIconsMatchAtlases(t *testing.T) {
	data, err := files.ReadFile("icons/icons.json")
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		Atlases []struct{ Icons []struct{ ID string } }
	}
	if err = json.Unmarshal(data, &index); err != nil {
		t.Fatal(err)
	}
	ids := IconIDs()
	if len(ids) == 0 || len(index.Atlases) == 0 {
		t.Fatal("missing icon inventory")
	}
	for i, atlas := range index.Atlases {
		var got []string
		for _, icon := range atlas.Icons {
			got = append(got, icon.ID)
		}
		slices.Sort(got)
		if !slices.Equal(slices.Compact(got), ids) {
			t.Fatalf("atlas %d and runtime icon names differ, run make genicons", i)
		}
	}
}

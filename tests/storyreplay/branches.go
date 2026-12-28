package storyreplay

import (
	"errors"
	"io"
	"strings"

	"go.akarpov.ru/aego/vfs/osfs"
)

const RelayPath = "assets/relays.aedialogue"

// AddBranchTakes reuses a localized cue at both endings of a private Last Signal fixture.
func AddBranchTakes(root string) ([]byte, error) {
	dir := osfs.Dir{Root: root}
	f, err := dir.Open(RelayPath)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return nil, err
	}
	src := string(data)
	start, end := strings.Index(src, `line "Instructions"`), strings.Index(src, `next={id="afterHint"`)
	if start < 0 || end < start {
		return nil, errors.New("missing localized line")
	}
	line := src[start:end]
	for _, branch := range []struct{ title, id string }{{"Release", "open"}, {"Sealed", "sealed"}} {
		key := `"` + branch.title + `" id="` + branch.id + `"`
		cue := strings.Replace(line, `"Instructions" id="location"`, key, 1)
		finish := branch.id + "End"
		if strings.Count(src, "end "+key) != 1 {
			return nil, errors.New("missing or duplicate ending " + key)
		}
		src = strings.Replace(src, "end "+key, cue+`next={id="after`+branch.id+`" to="`+finish+`"}}
  end "`+branch.title+`" id="`+finish+`"`, 1)
	}
	if err := dir.WriteFile(RelayPath, []byte(src)); err != nil {
		return nil, err
	}
	return []byte(src), nil
}

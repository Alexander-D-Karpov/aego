package state

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.akarpov.ru/aego/engine/settings"
	"go.akarpov.ru/aego/format/aetext"
	"go.akarpov.ru/aego/project"
)

const profilesFile = "player-presets.aetext"
const maxCollection = 1 << 20

// PlayerProfiles stores portable copies, separate from save slots and the current game profile.
type PlayerProfiles struct {
	names    []string
	data     [][]byte
	original []byte
	file     string
}

func validName(name string) bool {
	return name != "" && utf8.ValidString(name) && len(name) <= 96 && strings.TrimSpace(name) == name && !strings.ContainsFunc(name, unicode.IsControl)
}

func LoadPlayerProfiles(root string) (*PlayerProfiles, error) {
	p := &PlayerProfiles{file: userPath(root, profilesFile)}
	file, err := os.Open(p.file)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	p.original, err = io.ReadAll(io.LimitReader(file, maxCollection+1))
	if err != nil {
		return nil, err
	}
	invalid := errors.New("invalid local player presets")
	if len(p.original) > maxCollection {
		return nil, invalid
	}
	n, err := aetext.ParseLimited(p.original, profilesFile, aetext.Limits{MaxDepth: 4, MaxItems: 256})
	if err != nil {
		return nil, invalid
	}
	version, _ := n.Attr("version")
	if n.Head != "presets" || n.Label != "" || len(n.Attrs) != 1 || version.Kind != aetext.VInt || version.Int != 1 || len(n.Fields) > 0 || len(n.Blocks) > 32 {
		return nil, invalid
	}
	for _, b := range n.Blocks {
		data, _ := b.Field("preferences")
		if b.Head != "preset" || len(b.Attrs)+len(b.Blocks) != 0 || len(b.Fields) != 1 || data.Kind != aetext.VString || len(data.Str) > settings.MaxPreferences || !validName(b.Label) || slices.Contains(p.names, b.Label) {
			return nil, invalid
		}
		p.names = append(p.names, b.Label)
		p.data = append(p.data, []byte(data.Str))
	}
	return p, nil
}

func (p *PlayerProfiles) Names() []string { return slices.Clone(p.names) }
func (p *PlayerProfiles) Data(i int) []byte {
	if i < 0 || i >= len(p.data) {
		return nil
	}
	return slices.Clone(p.data[i])
}

func (p *PlayerProfiles) write(names []string, data [][]byte) error {
	n := &aetext.Node{Head: "presets", Attrs: []aetext.Field{{Name: "version", Value: aetext.Int(1)}}}
	for i, name := range names {
		b := &aetext.Node{Head: "preset", Label: name}
		b.SetField("preferences", aetext.String(string(data[i])))
		n.Blocks = append(n.Blocks, b)
	}
	after := aetext.Write(n)
	if len(after) > maxCollection {
		return errors.New("too many player presets")
	}
	if p.original == nil {
		if _, err := os.Lstat(p.file); !errors.Is(err, os.ErrNotExist) {
			return project.ErrChanged
		}
		if err := project.WriteAtomic(p.file, after); err != nil {
			return err
		}
	} else if err := project.WriteChecked(p.file, p.original, after); err != nil {
		return err
	}
	p.names, p.data, p.original = names, data, after
	return nil
}

func (p *PlayerProfiles) Add(name string, data []byte) error {
	if !validName(name) || slices.Contains(p.names, name) || len(p.names) >= 32 || len(data) == 0 || len(data) > settings.MaxPreferences {
		return errors.New("invalid or duplicate player preset")
	}
	return p.write(append(slices.Clone(p.names), name), append(slices.Clone(p.data), slices.Clone(data)))
}

func (p *PlayerProfiles) Rename(i int, name string) error {
	if i < 0 || i >= len(p.data) || !validName(name) || slices.Contains(p.names, name) {
		return errors.New("invalid or duplicate player preset name")
	}
	names := slices.Clone(p.names)
	names[i] = name
	return p.write(names, p.data)
}

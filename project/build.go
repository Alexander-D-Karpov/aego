package project

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/format/aetext"
)

const buildBlock = "buildPreset"
const MaxBuilds = 32

const (
	BuildDebug       = "debug"
	BuildDevelopment = "development"
	BuildRelease     = "release"
	BuildServer      = "server"
	BuildMobile      = "mobile"
)

func BuildModes() []string {
	return []string{BuildDevelopment, BuildRelease, BuildDebug, BuildServer, BuildMobile}
}

// CheckOnlyProfile identifies resource and module checks without an installable runtime.
func CheckOnlyProfile(mode string) bool {
	return mode == BuildServer || mode == BuildMobile
}

// BuildPreset holds portable choices. Output folders stay in editor user state.
type BuildPreset struct {
	Application   BuildApplication `json:"application,omitzero"`
	ID            string           `json:"id,omitempty"`
	Name          string           `json:"name,omitempty"`
	Target        string           `json:"target"`
	Mode          string           `json:"mode"`
	MaxBytes      int64            `json:"maxBytes,omitempty"`
	SinglePackage bool             `json:"singlePackage,omitempty"`
	Split         bool             `json:"split,omitempty"`
	Stored        bool             `json:"stored,omitempty"`
	TrimPrefabs   bool             `json:"trimPrefabs,omitempty"`
	PrefabFolders string           `json:"prefabFolders,omitempty"`
	StartMuted    bool             `json:"startMuted,omitempty"`
}

func (b BuildPreset) Duplicate(name string) BuildPreset {
	b.ID = ids.NewAssetID().String()
	b.Name = strings.TrimSpace(name)
	return b
}

func (b BuildPreset) Check() error {
	if err := b.Application.Check(); err != nil {
		return err
	}
	os, arch, explicit := strings.Cut(b.Target, "/")
	switch os {
	case "web", "host":
		if explicit {
			return fmt.Errorf("%s chooses its own architecture", os)
		}
	case "windows", "darwin", "linux":
		if explicit && arch != "amd64" && arch != "arm64" {
			return fmt.Errorf("invalid build architecture %q", arch)
		}
	default:
		return fmt.Errorf("unknown build target %q", b.Target)
	}
	if b.Mode != BuildDevelopment && b.Mode != BuildRelease && b.Mode != BuildDebug && !CheckOnlyProfile(b.Mode) {
		return fmt.Errorf("unknown build mode %q", b.Mode)
	}
	if b.MaxBytes < 0 || b.MaxBytes > 1<<42 {
		return fmt.Errorf("output budget must be between 0 and 4 TiB")
	}
	if b.Split && b.SinglePackage {
		return fmt.Errorf("choose either one package or separate level packages")
	}
	if (b.Stored || b.Split || b.SinglePackage) && b.Mode != BuildRelease {
		return fmt.Errorf("package options require release mode")
	}
	if _, err := ParsePrefabFolders(b.PrefabFolders); err != nil {
		return err
	}
	if b.StartMuted && b.Target != "web" {
		return fmt.Errorf("muted startup requires a web build")
	}
	return nil
}

// ParsePrefabFolders accepts literal project directories, with no recursive glob expansion.
func ParsePrefabFolders(s string) ([]string, error) {
	if s == "" {
		return nil, nil
	}
	if len(s) > 4096 || strings.Count(s, ",") >= 32 {
		return nil, fmt.Errorf("at most 32 prefab folders and 4096 bytes are allowed")
	}
	var dirs []string
	for name := range strings.SplitSeq(s, ",") {
		dir := strings.TrimSpace(name)
		if !ids.PrefabDirectory(dir) {
			return nil, fmt.Errorf("expected a project-relative prefab folder, got %q", name)
		}
		dirs = append(dirs, dir)
	}
	return dirs, nil
}

func ValidateBuilds(all []BuildPreset) error {
	if len(all) > MaxBuilds {
		return fmt.Errorf("at most %d build presets are supported", MaxBuilds)
	}
	for i, b := range all {
		id, err := ids.ParseAssetID(b.ID)
		if err != nil || id.IsZero() || id.String() != b.ID {
			return fmt.Errorf("invalid build ID %q", b.ID)
		}
		if b.Name == "" || len(b.Name) > 128 || !utf8.ValidString(b.Name) || strings.TrimSpace(b.Name) != b.Name || strings.IndexFunc(b.Name, unicode.IsControl) >= 0 || strings.ContainsAny(b.Name, "/\\:") {
			return fmt.Errorf("invalid build name %q", b.Name)
		}
		for _, prev := range all[:i] {
			if b.ID == prev.ID || strings.EqualFold(b.Name, prev.Name) || strings.EqualFold(b.Name, prev.ID) || strings.EqualFold(b.ID, prev.Name) {
				return fmt.Errorf("duplicate build name or ID %q", b.Name)
			}
		}
		if err := b.Check(); err != nil {
			return fmt.Errorf("build %q: %w", b.Name, err)
		}
	}
	return nil
}

func (p *Project) BuildPreset(key string) (BuildPreset, bool) {
	for _, b := range p.Builds {
		if b.ID == key || strings.EqualFold(b.Name, key) {
			return b, true
		}
	}
	return BuildPreset{}, false
}

func (b BuildPreset) Node() *aetext.Node {
	n := &aetext.Node{Head: buildBlock, Label: b.ID}
	n.SetField("version", aetext.Int(1))
	n.SetField("name", aetext.String(b.Name))
	n.SetField("target", aetext.String(b.Target))
	n.SetField("mode", aetext.String(b.Mode))
	n.SetField("maxBytes", aetext.Int(b.MaxBytes))
	n.SetField("split", aetext.Bool(b.Split))
	if b.SinglePackage {
		n.SetField("singlePackage", aetext.Bool(true))
	}
	n.SetField("stored", aetext.Bool(b.Stored))
	n.SetField("startMuted", aetext.Bool(b.StartMuted))
	n.SetField("trimPrefabs", aetext.Bool(b.TrimPrefabs))
	n.SetField("prefabFolders", aetext.String(b.PrefabFolders))
	for _, f := range b.applicationFields() {
		if *f.value != "" {
			n.SetField(f.name, aetext.String(*f.value))
		}
	}
	return n
}

type applicationField struct {
	name  string
	value *string
}

func (b *BuildPreset) applicationFields() []applicationField {
	a := &b.Application
	return []applicationField{{"appId", &a.AppID}, {"gameVersion", &a.GameVersion}, {"icon", &a.Icon}, {"mainScene", &a.MainScene}}
}

func DecodeBuildPreset(n *aetext.Node) (BuildPreset, error) {
	b := BuildPreset{ID: n.Label}
	if len(n.Blocks)+len(n.Attrs) > 0 {
		return b, fmt.Errorf("unexpected build attributes or sections")
	}
	schema := b.Node()
	schema.SetField("singlePackage", aetext.Bool(false))
	extra := b.applicationFields()
	for _, field := range extra {
		schema.SetField(field.name, aetext.String(""))
	}
	seen := map[string]bool{}
	for _, f := range n.Fields {
		v, ok := schema.Field(f.Name)
		if !ok || v.Kind != f.Value.Kind || seen[f.Name] {
			return b, fmt.Errorf("unknown, mistyped or repeated field %q", f.Name)
		}
		seen[f.Name] = true
		switch f.Name {
		case "name":
			b.Name = f.Value.Str
		case "target":
			b.Target = f.Value.Str
		case "mode":
			b.Mode = f.Value.Str
		case "maxBytes":
			b.MaxBytes = f.Value.Int
		case "singlePackage":
			b.SinglePackage = f.Value.Bool
		case "split":
			b.Split = f.Value.Bool
		case "stored":
			b.Stored = f.Value.Bool
		case "trimPrefabs":
			b.TrimPrefabs = f.Value.Bool
		case "prefabFolders":
			b.PrefabFolders = f.Value.Str
		case "startMuted":
			b.StartMuted = f.Value.Bool
		default:
			for _, field := range extra {
				if f.Name == field.name {
					*field.value = f.Value.Str
					break
				}
			}
		}
	}
	if v, _ := n.Field("version"); v.Int != 1 {
		return b, fmt.Errorf("unsupported build preset version %d", v.Int)
	}
	return b, nil
}

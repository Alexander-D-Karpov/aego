package project

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/format/aetext"
)

const (
	FileName = "project.aego"
	Version  = 1
	Space2D  = "2d"
	Space3D  = "3d"
)

var (
	projectLimits = aetext.Limits{MaxDepth: 128, MaxItems: 1 << 18}
	DefaultDirs   = []string{"assets", "scenes", "scripts", "prefabs"}
	CoreBlocks    = []string{"window", "defaults", buildBlock, overrideBlock}
)

type WindowSettings struct {
	Width          int
	Height         int
	Title          string
	DirectTouch    bool
	AllowRecording bool
}

type Project struct {
	source       [sha256.Size]byte
	original     *originalDocument
	Root         string
	Name         string
	Module       string
	MainScene    ids.AssetID
	DefaultSpace string
	Window       WindowSettings
	Builds       []BuildPreset
	Overrides    []*aetext.Node
	Extra        []*aetext.Node
	Settings     *aetext.Node
	Native       bool
	Version      int
	GameVersion  string
	Icon         string
}

func (p *Project) AssetsDir() string {
	return filepath.Join(p.Root, "assets")
}

func (p *Project) ScenesDir() string {
	return filepath.Join(p.Root, "scenes")
}

func (p *Project) ScriptsDir() string {
	return filepath.Join(p.Root, "scripts")
}

func (p *Project) NativeDir() string {
	return filepath.Join(p.Root, "native")
}

func (p *Project) CacheDir() string {
	return filepath.Join(p.Root, ".aego", "cache")
}

func (p *Project) GeneratedDir() string {
	return filepath.Join(p.Root, ".aego", "generated")
}

func (p *Project) BuildDir() string {
	return filepath.Join(p.Root, ".aego", "build")
}

func (p *Project) FilePath() string {
	return filepath.Join(p.Root, FileName)
}

func (p *Project) PrefabsDir() string {
	return filepath.Join(p.Root, "prefabs")
}

func (p *Project) EnsureDirs() ([]string, error) {
	var made []string
	for _, d := range DefaultDirs {
		abs := filepath.Join(p.Root, d)
		_, err := os.Stat(abs)
		if err == nil {
			continue
		}
		if !os.IsNotExist(err) {
			return made, errs.Wrap(err, errs.VFSIO, "cannot check the project layout").With(log.F("dir", d))
		}
		if err := os.MkdirAll(abs, 0o755); err != nil {
			return made, errs.Wrap(err, errs.VFSIO, "cannot create a project folder").With(log.F("dir", d))
		}
		made = append(made, d)
	}
	return made, nil
}

func Find(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", errs.Wrap(err, errs.VFSBadPath, "cannot resolve the start directory")
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, FileName)); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errs.New(errs.ProjectNotFound, "no project.aego found in this directory or its parents",
				log.F("start", start))
		}
		dir = parent
	}
}

func (p *Project) Block(head string) *aetext.Node {
	for _, b := range p.Extra {
		if b.Head == head {
			return b
		}
	}
	return nil
}

func (p *Project) SetBlock(n *aetext.Node) {
	p.ReplaceBlock(n, n.Head)
}

func (p *Project) RemoveBlock(heads ...string) {
	p.ReplaceBlock(nil, heads...)
}

func (p *Project) ReplaceBlock(n *aetext.Node, heads ...string) {
	out := make([]*aetext.Node, 0, len(p.Extra)+1)
	placed := false
	for _, b := range p.Extra {
		if !slices.Contains(heads, b.Head) {
			out = append(out, b)
			continue
		}
		if !placed && n != nil {
			out = append(out, n)
		}
		placed = true
	}
	if !placed && n != nil {
		out = append(out, n)
	}
	p.Extra = out
}

func Load(root string) (*Project, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, errs.Wrap(err, errs.VFSBadPath, "cannot resolve the project directory")
	}
	data, err := os.ReadFile(filepath.Join(abs, FileName))
	if err != nil {
		return nil, errs.Wrap(err, errs.ProjectNotFound, "cannot read project.aego").
			With(log.F("root", abs))
	}
	return Decode(abs, data)
}

// Decode reads a snapshot without creating a project or polling the filesystem.
func Decode(abs string, data []byte) (*Project, error) {
	doc, err := aetext.ParseLimited(data, FileName, projectLimits)
	if err != nil {
		return nil, err
	}
	if doc.Head != "project" {
		return nil, errs.New(errs.ProjectBadFile, "not a project file", log.F("head", doc.Head))
	}
	p := &Project{source: sha256.Sum256(data), Root: abs, Version: Version, DefaultSpace: Space2D, Window: WindowSettings{Width: 1280, Height: 720}}
	if v, ok := doc.Attr("version"); ok {
		if v.Kind != aetext.VInt || v.Int < 1 {
			return nil, errs.New(errs.ProjectBadFile, "invalid project version")
		}
		if v.Int > Version {
			return nil, errs.New(errs.ProjectBadFile, "project was written by a newer engine",
				log.F("version", v.Int), log.F("supported", Version))
		}
	}
	if v, ok := doc.Field("name"); ok {
		p.Name = v.Str
	}
	if v, ok := doc.Field("module"); ok {
		p.Module = v.Str
		if !ValidModule(p.Module) {
			return nil, errs.New(errs.ProjectBadFile, "module must match [a-z0-9_/-]+ with no dots",
				log.F("module", p.Module))
		}
		if ReservedModule(p.Module) {
			return nil, errs.New(errs.ProjectBadFile, "module path aego is reserved for the engine",
				log.F("module", p.Module))
		}
	}
	if v, ok := doc.Field("native"); ok {
		p.Native = v.Bool
	}
	if v, ok := doc.Field("gameVersion"); ok {
		p.GameVersion = v.Str
	}
	if v, ok := doc.Field("icon"); ok {
		p.Icon = filepath.ToSlash(v.Str)
	}
	if v, ok := doc.Field("defaultSpace"); ok {
		if v.Str != Space2D && v.Str != Space3D {
			return nil, errs.New(errs.ProjectBadFile, "defaultSpace must be \"2d\" or \"3d\"", log.F("defaultSpace", v.Str))
		}
		p.DefaultSpace = v.Str
	}
	if v, ok := doc.Field("mainScene"); ok && v.Str != "" {
		id, err := ids.ParseAssetID(v.Str)
		if err != nil {
			return nil, errs.Wrap(err, errs.ProjectBadFile, "mainScene is not a valid asset id")
		}
		p.MainScene = id
	}
	if w := doc.Block("window", ""); w != nil {
		if v, ok := w.Field("width"); ok {
			p.Window.Width = int(v.AsInt())
		}
		if v, ok := w.Field("height"); ok {
			p.Window.Height = int(v.AsInt())
		}
		if v, ok := w.Field("allowRecording"); ok {
			if v.Kind != aetext.VBool {
				return nil, errs.New(errs.ProjectBadFile, "window.allowRecording must be true or false")
			}
			p.Window.AllowRecording = v.Bool
		}
		if v, ok := w.Field("directTouch"); ok {
			if v.Kind != aetext.VBool {
				return nil, errs.New(errs.ProjectBadFile, "window.directTouch must be true or false")
			}
			p.Window.DirectTouch = v.Bool
		}
		if v, ok := w.Field("title"); ok {
			p.Window.Title = v.Str
		}
	}
	if b := doc.Block("defaults", ""); b != nil {
		p.Settings = b
	}
	for _, b := range doc.Blocks {
		if b.Head == overrideBlock {
			p.Overrides = append(p.Overrides, b)
		}
		if b.Head == buildBlock {
			preset, err := DecodeBuildPreset(b)
			if err != nil {
				return nil, errs.Wrap(err, errs.ProjectBadFile, "invalid build preset "+b.Label)
			}
			p.Builds = append(p.Builds, preset)
		}
		if !slices.Contains(CoreBlocks, b.Head) {
			p.Extra = append(p.Extra, b)
		}
	}
	if err := ValidateBuilds(p.Builds); err != nil {
		return nil, errs.Wrap(err, errs.ProjectBadFile, "invalid build presets")
	}
	if err := p.CheckOverrides(); err != nil {
		return nil, errs.Wrap(err, errs.ProjectBadFile, "invalid project overrides")
	}
	if p.Name == "" {
		p.Name = filepath.Base(abs)
	}
	if p.Window.Title == "" {
		p.Window.Title = p.Name
	}
	if p.Window.Width <= 0 {
		p.Window.Width = 1280
	}
	if p.Window.Height <= 0 {
		p.Window.Height = 720
	}
	p.original = &originalDocument{raw: string(data), model: p.model().Clone()}
	return p, nil
}

func (p *Project) model() *aetext.Node {
	root := &aetext.Node{Head: "project"}
	root.Attrs = append(root.Attrs, aetext.Field{Name: "version", Value: aetext.Int(Version)})
	root.Fields = append(root.Fields,
		aetext.Field{Name: "name", Value: aetext.String(p.Name)},
		aetext.Field{Name: "module", Value: aetext.String(p.Module)},
		aetext.Field{Name: "mainScene", Value: aetext.AssetRef(p.MainScene.String())},
		aetext.Field{Name: "native", Value: aetext.Bool(p.Native)},
	)
	if p.GameVersion != "" {
		root.Fields = append(root.Fields, aetext.Field{Name: "gameVersion", Value: aetext.String(p.GameVersion)})
	}
	if p.Icon != "" {
		root.Fields = append(root.Fields, aetext.Field{Name: "icon", Value: aetext.String(p.Icon)})
	}
	if p.DefaultSpace == Space3D {
		root.Fields = append(root.Fields, aetext.Field{Name: "defaultSpace", Value: aetext.String(Space3D)})
	}
	title := p.Window.Title
	if title == "" {
		title = p.Name
	}
	window := &aetext.Node{Head: "window"}
	window.Fields = append(window.Fields,
		aetext.Field{Name: "width", Value: aetext.Int(int64(p.Window.Width))},
		aetext.Field{Name: "height", Value: aetext.Int(int64(p.Window.Height))},
		aetext.Field{Name: "title", Value: aetext.String(title)},
	)
	if p.Window.AllowRecording {
		window.SetField("allowRecording", aetext.Bool(true))
	}
	if p.Window.DirectTouch {
		window.SetField("directTouch", aetext.Bool(true))
	}
	root.Blocks = append(root.Blocks, window)
	if p.Settings != nil && len(p.Settings.Blocks)+len(p.Settings.Fields)+len(p.Settings.Attrs) > 0 {
		root.Blocks = append(root.Blocks, p.Settings)
	}
	for _, preset := range p.Builds {
		root.Blocks = append(root.Blocks, preset.Node())
	}
	root.Blocks = append(root.Blocks, p.Overrides...)
	root.Blocks = append(root.Blocks, p.Extra...)
	return root
}

func Create(root, name string, native bool) (*Project, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, errs.Wrap(err, errs.VFSBadPath, "cannot resolve the project directory")
	}
	if _, err := os.Stat(filepath.Join(abs, FileName)); err == nil {
		return nil, errs.New(errs.ProjectExists, "a project already exists here", log.F("root", abs))
	}
	if name == "" {
		name = filepath.Base(abs)
	}
	p := &Project{
		Root:   abs,
		Name:   name,
		Module: ModuleName(name),
		Native: native,
		Window: WindowSettings{Width: 1280, Height: 720, Title: name},
	}
	dirs := []string{
		p.AssetsDir(),
		p.ScenesDir(),
		p.ScriptsDir(),
		p.CacheDir(),
		filepath.Join(p.Root, "exports"),
	}
	if native {
		dirs = append(dirs, p.NativeDir(), p.GeneratedDir())
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, errs.Wrap(err, errs.VFSIO, "cannot create the project layout")
		}
	}
	if err := p.Save(); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(abs, ".gitignore"), []byte(gitignore), 0o644); err != nil {
		return nil, errs.Wrap(err, errs.VFSIO, "cannot write .gitignore")
	}
	return p, nil
}

const gitignore = `.aego/
exports/
`

// ValidModule reports whether s matches [a-z0-9_/-]+; no dots, so abi splits names on the last dot.
func ValidModule(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '_' || c == '/' || c == '-':
		default:
			return false
		}
	}
	return true
}

func ReservedModule(s string) bool {
	return s == "aego" || strings.HasPrefix(s, "aego/") || s == "go.akarpov.ru/aego" || strings.HasPrefix(s, "go.akarpov.ru/aego/")
}

func ModuleName(name string) string {
	out := make([]byte, 0, len(name))
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'A' && c <= 'Z':
			out = append(out, c+32)
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			out = append(out, c)
		case c == ' ' || c == '_' || c == '-':
			if len(out) > 0 && out[len(out)-1] != '-' {
				out = append(out, '-')
			}
		}
	}
	if len(out) == 0 {
		return "game"
	}
	return string(out)
}

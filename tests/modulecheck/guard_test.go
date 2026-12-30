package modulecheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

var kernelAndEditor = []string{
	"go.akarpov.ru/aego/engine/schema/...", "go.akarpov.ru/aego/scene/...", "go.akarpov.ru/aego/render/...", "go.akarpov.ru/aego/asset/...", "go.akarpov.ru/aego/engine/...",
	"go.akarpov.ru/aego/script/...", "go.akarpov.ru/aego/ui/...", "go.akarpov.ru/aego/project/...",
	"go.akarpov.ru/aego/editor/core/...", "go.akarpov.ru/aego/editor/ext/...", "go.akarpov.ru/aego/editor/panels/...",
}

func repoRoot(t *testing.T) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

func TestKernelDoesNotImportModules(t *testing.T) {
	checkKernelImports(t)
}

func checkKernelImports(t *testing.T) {
	t.Helper()
	args := append([]string{"list", "-deps", "-tags", "aego_nonative"}, kernelAndEditor...)
	cmd := exec.Command("go", args...)
	cmd.Dir = repoRoot(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(p, "go.akarpov.ru/aego/modules/") {
			parts := strings.Split(strings.TrimPrefix(p, "go.akarpov.ru/aego/modules/"), "/")
			if len(parts) >= 2 {
				switch parts[0] + "/" + parts[1] {
				case "animation/anim", "art/document", "dataasset/data", "savegame/save", "audio/core", "navigation/ai", "navigation/grid", "navigation/mesh":
					continue
				}
			}
			t.Errorf("kernel or editor reaches %s", p)
		}
	}
}

var physicsWords = regexp.MustCompile(`(?i)physics|PHY0\d\d|Body2D|Collider`)

// Frame phases are a kernel concept (docs/extensions.md), not the module.
var phaseNames = map[string]bool{"PrePhysics": true, "Physics": true, "PostPhysics": true}

func TestKernelDoesNotNamePhysics(t *testing.T) {
	root := repoRoot(t)
	dirs := []string{"scene", "render", "asset", "engine", "script", "ui", "project", "editor/core", "editor/ext", "editor/panels"}
	fset := token.NewFileSet()
	for _, d := range dirs {
		filepath.WalkDir(filepath.Join(root, d), func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if s, err := strconv.Unquote(lit.Value); err == nil && !phaseNames[s] && physicsWords.MatchString(s) {
					t.Errorf("%s: literal %q names physics", fset.Position(lit.Pos()), s)
				}
				return true
			})
			return nil
		})
	}
}

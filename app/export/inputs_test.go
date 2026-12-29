package export

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/app/export/pkgpolicy"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/project"
)

func TestRuntimeIdentityUsesCompiledSources(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	write := func(root, file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	collect := func(root string) runtimeTree {
		t.Helper()
		tree := runtimeTree{}
		if err := tree.collect(ctx, "game", root, append(os.Environ(), "GOWORK=off"), []string{"."}, nil); err != nil {
			t.Fatal(err)
		}
		for k := range tree {
			if strings.Contains(k, root) {
				t.Fatalf("absolute path in identity %q", k)
			}
		}
		return tree
	}
	digest := func(tree runtimeTree, config string) string {
		t.Helper()
		hash, err := tree.digest(ctx, config)
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	const main = "package main\nimport _ \"embed\"\n//go:embed colors.txt\nvar colors string\nfunc main(){}\n"
	a, b := t.TempDir(), t.TempDir()
	for _, dir := range []string{a, b} {
		write(dir, "go.mod", "module example.org/game\n\ngo 1.25\n")
		write(dir, "main.go", main)
		write(dir, "colors.txt", "blue")
	}
	tree := collect(a)
	base := digest(tree, "web")
	if got := digest(collect(b), "web"); got != base {
		t.Fatal("project move changed runtime hash")
	}
	write(a, "color_test.go", "package main\n")
	if digest(collect(a), "web") != base {
		t.Fatal("test file changed the player")
	}
	if digest(tree, "linux") == base {
		t.Fatal("ignored target")
	}
	write(a, "colors.txt", "grey")
	if digest(tree, "web") == base {
		t.Fatal("ignored embed")
	}
	write(a, "colors.txt", "blue")
	write(a, "main.go", strings.Replace(main, "main(){}", "main(){print(colors)}", 1))
	if digest(tree, "web") == base {
		t.Fatal("ignored edited source")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := tree.digest(cancelled, "web"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestBuildIdentitySeparatesImportedContentFromSettings(t *testing.T) {
	s, files, id := preparedMaterialSnapshot(t, "", "")
	s.assets = []pipeline.AssetInfo{{ID: id, Importer: "shader", ImporterVersion: 1, InputHash: "original"}}
	p := &project.Project{Name: "Demo", Module: "game", Root: t.TempDir()}
	hash := func(opt Options) string {
		t.Helper()
		s.content = make(map[string][sha256.Size]byte)
		if _, ds := freezeArtifacts(s.idx, s.files, s.content); len(ds) != 0 {
			t.Fatal(ds)
		}
		return s.identity(p, "web", "release", opt)
	}
	base := hash(Options{})
	if hash(Options{}) != base {
		t.Fatal("unstable identity")
	}
	check := func(label string, opt Options) {
		t.Helper()
		now := hash(opt)
		if now == base || buildIdentity(now, "runtime") == buildIdentity(base, "runtime") {
			t.Errorf("ignored %s", label)
		}
	}
	check("application ID", Options{Application: project.BuildApplication{AppID: "org.example.beta"}})
	s.assets[0].ImporterVersion++
	check("importer", Options{})
	s.assets[0].ImporterVersion--
	s.assets[0].InputHash = "edited"
	check("source", Options{})
	s.assets[0].InputHash = "original"
	files["shader.aesh"][0] ^= 1
	check("artifact bytes", Options{})
	files["shader.aesh"][0] ^= 1
	p.Name = "Edited"
	check("configuration", Options{})
	p.Name = "Demo"
	check("folders", Options{TrimPrefabs: true, PrefabFolders: "rooms"})
	check("packing", Options{Split: true})
	if hash(Options{}) != base || buildIdentity(base, "old") == buildIdentity(base, "new") {
		t.Fatal("unstable restore or ignored runtime")
	}
}

func TestStockPlayerBuildUsesSamePackageAcrossProjects(t *testing.T) {
	for _, osName := range []string{"js", "linux", "darwin", "windows"} {
		j := job{p: &project.Project{Root: t.TempDir(), Name: "Game", Module: "game"}, t: Target{OS: osName, Arch: "amd64"}, opt: Options{Engine: t.TempDir()}}
		_, root, pkg, src := j.mainDir()
		j.p.Root = t.TempDir()
		_, root2, pkg2, _ := j.mainDir()
		if root != root2 || pkg != pkg2 || strings.Contains(pkg, j.p.Root) {
			t.Fatal(pkg, pkg2)
		}
		if osName != "windows" && (src != nil || pkg != "./cmd/aego-runtime") {
			t.Fatal("unneeded main", pkg)
		}
	}
}

func TestReleaseImports(t *testing.T) {
	audit := &importAudit{forbidden: pkgpolicy.Forbidden()}
	for _, path := range []string{"editor/core", "script/compiler", "script/debugger", "modules/gameui/editor", "asset/importers/audio", "app/export", "tools/depcheck"} {
		if err := audit.record("go.akarpov.ru/aego/" + path); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("%s: %v", path, err)
		}
	}
	for _, path := range []string{"mygame/native", "go.akarpov.ru/aego/script/vm", "go.akarpov.ru/aego/runtime/player"} {
		if err := audit.record(path); err != nil {
			t.Fatal(err)
		}
	}
	if audit.packages != 3 {
		t.Fatal(audit.packages)
	}
}

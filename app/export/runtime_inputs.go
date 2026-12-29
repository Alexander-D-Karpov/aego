package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"go.akarpov.ru/aego/app/export/pkgpolicy"
	"go.akarpov.ru/aego/app/proc"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/script/bytecode"
)

type runtimePackage struct {
	ImportPath, Dir, Name                                                                                               string
	Standard                                                                                                            bool
	Module                                                                                                              *struct{ Path, Version, GoMod string }
	GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles, FFiles, SFiles, SwigFiles, SwigCXXFiles, SysoFiles, EmbedFiles []string
}

func (p *runtimePackage) files() []string {
	paths := slices.Concat(p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.FFiles, p.SFiles, p.SwigFiles, p.SwigCXXFiles, p.SysoFiles, p.EmbedFiles)
	slices.Sort(paths)
	return slices.Compact(paths)
}

const runtimeFields = "ImportPath,Dir,Name,Standard,Module,GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,FFiles,SFiles,SwigFiles,SwigCXXFiles,SysoFiles,EmbedFiles"

func runtimeCommand(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir, cmd.Env = dir, env
	proc.Hide(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s for runtime inputs: %w %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return data, nil
}

type runtimeTree map[string]string

type importAudit struct {
	forbidden []string
	packages  int
}

func (a *importAudit) record(name string) error {
	if a == nil {
		return nil
	}
	if local, ok := strings.CutPrefix(name, "go.akarpov.ru/aego/"); ok && pkgpolicy.Matches(a.forbidden, local) {
		return fmt.Errorf("release player imports development package %s", name)
	}
	a.packages++
	return nil
}

func (tree runtimeTree) collect(ctx context.Context, prefix, dir string, env, args []string, audit *importAudit) error {
	data, err := runtimeCommand(ctx, dir, env, append([]string{"list", "-deps", "-buildvcs=false", "-json=" + runtimeFields}, args...)...)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var p runtimePackage
		if err := dec.Decode(&p); err != nil {
			return err
		}
		if p.Standard {
			continue
		}
		if err := audit.record(p.ImportPath); err != nil {
			return err
		}
		name := p.ImportPath
		// The generated main is identified by its source and resource bytes.
		if p.Name == "main" {
			name = prefix + "/main"
		}
		if p.Module != nil && p.Module.GoMod != "" {
			tree[prefix+"/module/"+p.Module.Path+"@"+p.Module.Version] = p.Module.GoMod
		}
		for _, file := range p.files() {
			key := prefix + "/source/" + name + "/" + filepath.ToSlash(file)
			if p.Name == "main" {
				key = name + "/" + filepath.ToSlash(file)
			}
			tree[key] = filepath.Join(p.Dir, file)
		}
	}
	return nil
}

func (tree runtimeTree) digest(ctx context.Context, config string) (string, error) {
	names := make([]string, 0, len(tree))
	for name := range tree {
		names = append(names, name)
	}
	slices.Sort(names)
	h := sha256.New()
	fmt.Fprintf(h, "aego-runtime-v1/%q", config)
	buf := make([]byte, 64<<10)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		f, err := os.Open(tree[name])
		if err != nil {
			return "", fmt.Errorf("open runtime input %q: %w", name, err)
		}
		sum := sha256.New()
		_, err = io.CopyBuffer(sum, f, buf)
		f.Close()
		if err != nil {
			return "", fmt.Errorf("read runtime input %q: %w", name, err)
		}
		fmt.Fprintf(h, "/%q/%x", name, sum.Sum(nil))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Resolve the same package graph before compilation and again before replacing the user's build.
func (j *job) runtimeIdentity() (string, error) {
	_, root, pkg, _ := j.mainDir()
	env := j.runtimeEnv()
	ctx := j.ctx()
	toolchain, err := runtimeCommand(ctx, root, env, "env", "GOVERSION", "GOEXPERIMENT", "GOAMD64", "GOARM64", "GOWASM", "CGO_ENABLED", "GOFLAGS", "CC", "CGO_CFLAGS", "CGO_LDFLAGS")
	if err != nil {
		return "", err
	}
	tree := runtimeTree{}
	var audit *importAudit
	if j.profile == bundle.Release {
		audit = &importAudit{forbidden: pkgpolicy.Forbidden()}
	}
	if err := tree.collect(ctx, "game", root, env, []string{"-tags", j.runtimeTags(), pkg}, audit); err != nil {
		return "", err
	}
	if j.t.Web() {
		scripts := []string{webIndex, webLoader, webDelivery}
		if j.opt.hasCatalog() {
			scripts = append(scripts, offlinePage, offlineWorker, "patch.js")
		}
		if j.p.Window.AllowRecording {
			scripts = append(scripts, "recording.js")
		}
		for _, script := range scripts {
			raw, err := webFS.ReadFile("web/" + script)
			if err != nil {
				return "", err
			}
			toolchain = fmt.Appendf(toolchain, "/%s/%x", script, sha256.Sum256(raw))
		}
		host := filepath.Join(j.opt.Engine, "platform", "web")
		for _, file := range []string{"audio_worker.js", "audio_worker_host.js"} {
			tree["web/"+file] = filepath.Join(host, file)
		}
		src, err := wasmExecPath(j.goroot)
		if err != nil {
			return "", err
		}
		tree["web/wasm_exec.js"] = src
		worker := append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
		if err := tree.collect(ctx, "reactor", j.opt.Engine, worker, []string{"-buildmode=c-shared", "./cmd/aego-audio-worker"}, audit); err != nil {
			return "", err
		}
	} else {
		for _, file := range []string{"libSDL3.a", "SDL3.lib"} {
			path := filepath.Join(j.sdlDir(), file)
			if _, err := os.Stat(path); err == nil {
				tree["sdl/"+file] = path
			}
		}
	}
	if audit != nil {
		j.rep.CheckedPackages = audit.packages
	}
	config := fmt.Sprintf("%q/%q/%q/%q/%d/%d/%q", toolchain, j.t.String(), j.profile, j.runtimeTags(), bytecode.Version, bytecode.LangVersion, j.rep.Modules)
	return tree.digest(ctx, config)
}

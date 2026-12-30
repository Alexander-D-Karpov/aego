package export

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"go.akarpov.ru/aego/app/export/icon"
	"go.akarpov.ru/aego/app/export/webaudio"
	"go.akarpov.ru/aego/app/export/winres"
	"go.akarpov.ru/aego/app/proc"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/runtime/bundle"
)

const runtimeTag = "aego_runtime"

func (j *job) runtimeTags() string {
	if j.profile == bundle.Debug {
		return runtimeTag + ",aego_scriptdebug"
	}
	return runtimeTag
}

const nativeMain = `package main

import (
	"go.akarpov.ru/aego/runtime/player"
	native "%s/native"
)

func main() {
	player.Main(&native.Module{})
}
`

const plainMain = `package main

import "go.akarpov.ru/aego/runtime/player"

func main() {
	player.Main()
}
`

func (j *job) cc() string {
	if j.opt.CC != "" {
		return j.opt.CC
	}
	return os.Getenv("CC_" + strings.ToUpper(j.t.OS) + "_" + strings.ToUpper(j.t.Arch))
}

func (j *job) sdlDir() string {
	return filepath.Join(j.opt.Engine, ".cache", "native", j.t.OS+"_"+j.t.Arch, "lib")
}

func hasSDL(dir string) bool {
	for _, n := range []string{"libSDL3.a", "SDL3.lib"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			return true
		}
	}
	return false
}

func (j *job) toolchain() error {
	if j.opt.Engine == "" {
		return errs.New(errs.BuildFailed, "export needs the engine source tree, pass --engine or set AEGO_ROOT")
	}
	if _, err := exec.LookPath("go"); err != nil {
		return errs.New(errs.BuildFailed, "export needs the Go toolchain on this machine; the exported game does not, see docs/export.md")
	}
	if j.t.Web() {
		root, err := goRoot()
		if err != nil {
			return err
		}
		if _, err := wasmExecPath(root); err != nil {
			return err
		}
		j.goroot = root
		return nil
	}
	cc := strings.TrimSpace(j.cc())
	if !j.t.Host() && cc == "" {
		return errs.New(errs.BuildFailed, "exporting to "+j.t.String()+" from "+runtime.GOOS+"/"+runtime.GOARCH+
			" needs a C compiler for the target: pass --cc or set CC_"+strings.ToUpper(j.t.OS)+"_"+strings.ToUpper(j.t.Arch)+
			" (mingw, zig cc or osxcross), see docs/export.md")
	}
	if cc != "" {
		if _, err := exec.LookPath(strings.Fields(cc)[0]); err != nil {
			return errs.New(errs.BuildFailed, "the C compiler "+cc+" is not in PATH")
		}
	}
	if !hasSDL(j.sdlDir()) {
		cmd := "make bootstrap"
		if !j.t.Host() {
			cmd = "GOOS=" + j.t.OS + " GOARCH=" + j.t.Arch + " CC='" + cc + "' make bootstrap"
		}
		return errs.New(errs.BuildFailed, "SDL3 for "+j.t.String()+" is not built; run `"+cmd+"` in "+j.opt.Engine, log.F("lib", j.sdlDir()))
	}
	return nil
}

func (j *job) mainDir() (dir, root, pkg string, src []byte) {
	if !j.native && j.t.OS != "windows" {
		return "", j.opt.Engine, "./cmd/aego-runtime", nil
	}
	root, pkg, src = j.opt.Engine, "./.cache/export", []byte(plainMain)
	if j.native {
		root, pkg, src = j.p.Root, "./.aego/generated/runtime", []byte(fmt.Sprintf(nativeMain, j.p.Module))
	}
	if j.t.OS == "windows" {
		pkg += "/windows-" + j.resourceKey
	}
	return filepath.Join(root, pkg), root, pkg, src
}

func (j *job) windowsResources() ([]byte, error) {
	var icons []winres.Icon
	if j.icon != nil {
		for _, n := range winres.IconSizes {
			data, err := icon.PNG(icon.Sized(j.icon, n))
			if err != nil {
				return nil, err
			}
			icons = append(icons, winres.Icon{Size: n, PNG: data})
		}
	}
	v := GameVersion(j.p)
	internal := j.opt.Application.AppID
	if internal == "" {
		internal = j.p.Module
	}
	data, err := winres.Syso(j.t.Arch, icons, winres.Info{
		Product: j.p.Name, Description: j.p.Name, Original: j.l.exe, Internal: internal,
		VersionText: v, Version: winres.ParseVersion(v),
	}, true)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func writeGenerated(file string, data []byte) error {
	if prev, err := os.ReadFile(file); err == nil && bytes.Equal(prev, data) {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".main-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), file)
}

func (j *job) runtimeEnv() []string {
	cgo := "CGO_ENABLED=1"
	if j.t.Web() {
		cgo = "CGO_ENABLED=0"
	}
	env := append(os.Environ(), "GOOS="+j.t.OS, "GOARCH="+j.t.Arch, cgo)
	if cc := strings.TrimSpace(j.cc()); cc != "" && !j.t.Web() {
		env = append(env, "CC="+cc)
	}
	if j.t.OS == "darwin" {
		env = append(env, "MACOSX_DEPLOYMENT_TARGET=11.0")
	}
	return env
}

func (j *job) build() error {
	var resources []byte
	if j.t.OS == "windows" {
		var err error
		resources, err = j.windowsResources()
		if err != nil {
			return err
		}
		sum := sha256.Sum256(resources)
		j.resourceKey = hex.EncodeToString(sum[:12])
	}
	dir, root, pkg, src := j.mainDir()
	if src != nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return errs.Wrap(err, errs.VFSIO, "cannot create the runtime build directory")
		}
		if err := writeGenerated(filepath.Join(dir, "main.go"), src); err != nil {
			return errs.Wrap(err, errs.VFSIO, "cannot write the runtime main")
		}
		if resources != nil {
			if err := writeGenerated(filepath.Join(dir, "rsrc_windows_"+j.t.Arch+".syso"), resources); err != nil {
				return errs.Wrap(err, errs.VFSIO, "cannot write the Windows resources")
			}
		}
	}
	bin := j.l.binary()
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return errs.Wrap(err, errs.VFSIO, "cannot create the binary directory")
	}
	args := []string{"build", "-buildvcs=false", "-tags", j.runtimeTags(), "-o", bin}
	ld := ""
	if j.profile == bundle.Release {
		args = append(args, "-trimpath")
		ld = "-s -w"
		if j.t.OS == "windows" {
			ld += " -H=windowsgui"
		}
	}
	if j.t.OS == "windows" {
		ld = strings.TrimSpace(ld + ` -extldflags "-static"`)
	}
	if ld != "" {
		args = append(args, "-ldflags", ld)
	}
	args = append(args, pkg)
	cmd := exec.CommandContext(j.ctx(), "go", args...)
	cmd.Dir = root
	proc.Hide(cmd)
	cmd.Env = j.runtimeEnv()
	fingerprint, err := j.runtimeIdentity()
	if err != nil {
		return errs.Wrap(err, errs.BuildFailed, "cannot resolve runtime build inputs")
	}
	j.rep.RuntimeInputs = fingerprint
	j.rep.Inputs = buildIdentity(j.rep.ProjectInputs, fingerprint)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return errs.New(errs.BuildFailed, "go build of the runtime failed:\n"+strings.TrimSpace(string(out)))
	}
	if err := j.measureBinary(); err != nil {
		return err
	}
	if j.t.Web() {
		if err := webaudio.BuildContext(j.ctx(), j.opt.Engine, j.out, j.profile == bundle.Release); err != nil {
			return errs.Wrap(err, errs.BuildFailed, "cannot build the web audio worker")
		}
	}
	return nil
}

func (j *job) measureBinary() error {
	bin := j.l.binary()
	st, err := os.Lstat(bin)
	if err != nil {
		return errs.Wrap(err, errs.BuildFailed, "cannot inspect the runtime binary")
	}
	if !st.Mode().IsRegular() || st.Size() == 0 {
		return errs.New(errs.BuildFailed, "expected a non-empty runtime executable")
	}
	j.rep.Binary = j.rel(bin)
	j.rep.BinarySize = st.Size()
	return nil
}

func (j *job) rel(path string) string {
	r, err := filepath.Rel(j.out, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(r)
}

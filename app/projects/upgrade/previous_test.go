//go:build aego_export_smoke && !js

package upgrade

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.akarpov.ru/aego/project"
)

// Build against the editor from the same commit as each archived example.
func TestPreviousEditor(t *testing.T) {
	for _, h := range history {
		t.Run(h.version, func(t *testing.T) {
			ctx := t.Context()
			src := h.extract(t)
			before := review(t, src)
			backup := filepath.Join(t.TempDir(), "backup")
			if err := Backup(ctx, src, backup, before.ID); err != nil {
				t.Fatal(err)
			}
			for _, back := range []bool{false, true} {
				if _, err := Apply(ctx, src, backup, before.ID, back); err != nil {
					t.Fatal(err)
				}
				assertFiles(t, src, before, !back)
			}
			root := extractTree(t, h.commit, "editor")
			mod := strings.Fields(sourceText(t, root, "go.mod"))[1]
			if mod != "aego" && mod != "go.akarpov.ru/aego" {
				t.Fatal(mod)
			}
			file(t, filepath.Join(root, "open_previous.go"), strings.ReplaceAll(previousEditor, "MODULE/", mod+"/"))
			bin := filepath.Join(t.TempDir(), "editor.exe")
			cmd := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-tags=aego_nonative", "-o", bin, "open_previous.go")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GOENV=off", "GOPROXY=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("build %s: %v %s", h.commit, err, out)
			}
			home := t.TempDir()
			cmd = exec.CommandContext(ctx, bin, src)
			cmd.Dir = home
			cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+home, "XDG_CACHE_HOME="+home, "XDG_DATA_HOME="+home, "USERPROFILE="+home, "LOCALAPPDATA="+home, "APPDATA="+home, "SDL_AUDIO_DRIVER=dummy", "SDL_AUDIODRIVER=dummy")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("editor %s: %v %s", h.commit, err, out)
			}
			if hash([]byte(sourceText(t, src, project.FileName))) != before.Before {
				t.Fatal("editor changed the restored settings")
			}
			assertFiles(t, src, before, false)
			t.Logf("upgrade %s/old-editor checked", h.version)
		})
	}
}

const previousEditor = `package main

import (
    "os"

    "MODULE/app/edit"
    "MODULE/core/log"
    "MODULE/project"
)

func main() {
    p,err:=project.Load(os.Args[1])
    if err!=nil{panic(err)}
    s,err:=edit.Open(p,edit.Config{Headless:true,NoWatch:true,Logger:log.Nop()})
    if err!=nil{panic(err)}
    defer s.Close()
    if !s.Step(){panic("editor closed on startup")}
    pc:=s.App.Play()
    if err:=pc.StartProject();err!=nil{panic(err)}
    for range 30{pc.Tick(1.0/60)}
    if pc.Scene()==nil{panic("no running scene")}
    pc.Stop()
    if !s.Step(){panic("editor closed after Stop")}
}
`

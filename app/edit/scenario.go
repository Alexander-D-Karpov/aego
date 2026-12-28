package edit

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"go.akarpov.ru/aego/app/edit/internal/playcopy"
	"go.akarpov.ru/aego/app/run"
	editor "go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/project"
)

type scenarioOutput struct{ buf bytes.Buffer }

func (b *scenarioOutput) Write(p []byte) (int, error) {
	if len(p) > 8<<20-b.buf.Len() {
		return 0, errors.New("scenario output exceeds 8 MiB")
	}
	return b.buf.Write(p)
}

// A child owns the graphics context. Its working directory is an isolated copy with current document overlays.
func renderScenario(parent context.Context, p *project.Project, req editor.TestRequest) (*run.TestSuite, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	id := strings.TrimSuffix(path.Base(req.File), ".scenario.json")
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	args := []string{"--tool", "test", "--scenario", id, "--render", "--json"}
	if span := req.Movie; span != (editor.RecordingRange{}) {
		value := fmt.Sprintf("%d..%d", span.First, span.Last)
		switch {
		case span.BeforeFailure > 0:
			value = fmt.Sprintf("failure:%d", span.BeforeFailure)
		case span.After != "":
			value = fmt.Sprintf("after:%s:%d", span.After, span.Frames)
		}
		if span.Audio {
			value += "+audio"
		}
		args = append(args, "--movie", value)
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = p.Root
	cmd.Env = append(os.Environ(), "SDL_AUDIO_DRIVER=dummy", "SDL_AUDIODRIVER=dummy")
	m := req.Movie
	return runRendered(ctx, cmd, p, id, run.MovieRange{First: m.First, Last: m.Last, After: m.After, Frames: m.Frames, BeforeFailure: m.BeforeFailure, Audio: m.Audio})
}

func runRendered(ctx context.Context, cmd *exec.Cmd, p *project.Project, id string, movie run.MovieRange) (*run.TestSuite, error) {
	var out, diag scenarioOutput
	cmd.Stdout, cmd.Stderr = &out, &diag
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var suite run.TestSuite
	if json.Unmarshal(out.buf.Bytes(), &suite) != nil {
		if msg := strings.TrimSpace(diag.buf.String()); msg != "" {
			return nil, errors.New(msg[:min(len(msg), 4096)])
		}
		if err != nil {
			return nil, err
		}
		return nil, errors.New("missing or incomplete rendered scenario result")
	}
	if err != nil {
		var failure *exec.ExitError
		if !errors.As(err, &failure) || failure.ExitCode() != 1 || suite.Failed != 1 {
			return nil, err
		}
	} else if suite.Passed != 1 {
		return nil, errors.New("rendered scenario result contradicts process exit status")
	}
	if err := suite.ValidateRendered(p, id, movie); err != nil {
		return nil, err
	}
	return &suite, nil
}

type scenarioCaptures struct {
	root         *os.Root
	stage, final string
	files        []string
}

// The UI thread publishes the whole directory only after checking the request again.
func (c *scenarioCaptures) finish(publish bool) error {
	if c.root == nil {
		return nil
	}
	if c.stage == "" {
		return c.root.Close()
	}
	defer c.root.Close()
	if !publish {
		c.discard()
		return nil
	}
	err := c.root.Rename(c.stage, c.final)
	if err != nil {
		c.discard()
	}
	return err
}

func (c *scenarioCaptures) discard() {
	for _, name := range c.files {
		_ = c.root.Remove(filepath.Join(c.stage, name))
	}
	_ = c.root.Remove(c.stage)
}

func (c *scenarioCaptures) prepare(ctx context.Context, source, projectRoot string, r run.ScenarioResult) ([]string, error) {
	paths := append([]string{}, r.Captures...)
	for _, g := range r.Goldens {
		if g.Diff != "" {
			paths = append(paths, g.Diff)
		}
	}
	if r.Movie != nil {
		paths = append(paths, r.Movie.Path)
	}
	if len(paths) == 0 {
		return nil, nil
	}
	if len(paths) > 7 {
		return nil, errors.New("too many captured artifacts")
	}
	src, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	dst, err := os.OpenRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	c.root = dst
	const parent = ".aego/cache/runs"
	if err = dst.MkdirAll(filepath.FromSlash(parent), 0700); err != nil {
		return nil, err
	}
	key := rand.Text()
	folder := filepath.Join(filepath.FromSlash(parent), ".pending-"+key)
	if err = dst.Mkdir(folder, 0700); err != nil {
		return nil, err
	}
	c.stage, c.final = folder, filepath.Join(filepath.FromSlash(parent), "scenario-"+key)
	var results []string
	remaining := int64(512 << 20)
	for _, rel := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if path.Dir(rel) != parent || strings.ContainsAny(rel, "\\:") || path.Clean(rel) != rel || path.Ext(rel) != ".png" && path.Ext(rel) != ".mkv" {
			return nil, errors.New("invalid captured artifact path")
		}
		name := filepath.FromSlash(rel)
		st, err := src.Lstat(name)
		if err != nil || !st.Mode().IsRegular() || st.Size() > remaining || st.Size() == 0 {
			return nil, errors.New("invalid capture or size limit exceeded")
		}
		input, err := src.Open(name)
		if err != nil {
			return nil, err
		}
		defer input.Close()
		target := filepath.Join(folder, filepath.Base(name))
		output, err := dst.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
		c.files = append(c.files, filepath.Base(name))
		n, err := playcopy.CopyFile(ctx, output, input, st.Size()+1)
		closed := output.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || closed != nil || n != st.Size() {
			return nil, errors.New("could not copy captured artifact")
		}
		remaining -= n
		results = append(results, filepath.Join(projectRoot, c.final, filepath.Base(name)))
	}
	return results, nil
}

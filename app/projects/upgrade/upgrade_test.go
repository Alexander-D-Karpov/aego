//go:build !js

package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/errs"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
)

const axes = `project version=1 {
  name="Радио"
  module="radio"
  future { text="мир" } // keep
  input { axes { move { negative=A positive=D } } }
}
`

func file(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
func setup(t *testing.T) (string, string, *Plan) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "game")
	file(t, filepath.Join(src, project.FileName), axes)
	file(t, filepath.Join(src, "tests", "ручная.txt"), "untracked")
	file(t, filepath.Join(src, ".env"), "private")
	file(t, filepath.Join(src, "tests", "slot.aesave"), "player")
	plan, err := Preview(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Inputs) != 2 || len(plan.Steps) != 1 || plan.Steps[0].From != 1 || plan.Steps[0].To != 2 || !strings.Contains(string(plan.result), "// keep") || !strings.Contains(string(plan.result), "Key.A/Key.D") {
		t.Fatal(plan)
	}
	if _, err := os.Stat(filepath.Join(src, ".aego")); !os.IsNotExist(err) {
		t.Fatal("preview wrote to project")
	}
	backup := filepath.Join(dir, "backup")
	if err := Backup(t.Context(), src, backup, plan.ID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".env", "tests/slot.aesave"} {
		if _, err := os.Stat(filepath.Join(backup, "original", name)); !os.IsNotExist(err) {
			t.Fatalf("included %s", name)
		}
	}
	return src, backup, plan
}

func TestBackupConflictAndRecovery(t *testing.T) {
	src, backup, pl := setup(t)
	ctx := t.Context()
	if err := Copy(ctx, src, filepath.Join(src, "recursive"), pl.ID); err == nil {
		t.Fatal("recursive copy")
	}
	path := filepath.Join(src, "tests", "ручная.txt")
	file(t, path, "modified")
	if _, err := Apply(ctx, src, backup, pl.ID, false); err == nil || !strings.Contains(err.Error(), "ручная.txt") {
		t.Fatalf("stale input %v", err)
	}
	file(t, path, "untracked")
	p, err := project.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := pipeline.WithProjectWrite(p, func() error {
		if _, err := Apply(ctx, src, backup, pl.ID, false); err == nil || !strings.Contains(err.Error(), "busy") {
			t.Fatalf("writer conflict %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if s, err := Apply(ctx, src, backup, pl.ID, false); err != nil || s.State != "upgraded" {
		t.Fatal(s, err)
	}
	next, err := Preview(ctx, src)
	if err != nil || next.Before != next.After || len(next.Steps) > 0 {
		t.Fatal(next, err)
	}
	file(t, path, "author edits")
	file(t, filepath.Join(src, "tests", "slot.aesave"), "new slot")
	if _, err := Apply(ctx, src, backup, pl.ID, true); err == nil {
		t.Fatal("changed source rolled back")
	}
	copy := filepath.Join(filepath.Dir(src), "restored")
	if err := RestoreCopy(ctx, backup, copy, pl.ID); err != nil {
		t.Fatal(err)
	}
	for name, expected := range map[string]string{path: "author edits", filepath.Join(src, "tests", "slot.aesave"): "new slot", filepath.Join(copy, project.FileName): axes} {
		if b, err := os.ReadFile(name); err != nil || string(b) != expected {
			t.Fatalf("%s: %q %v", name, b, err)
		}
	}
	file(t, filepath.Join(backup, "original", "tests", "ручная.txt"), "corrupted")
	if _, err = Verify(ctx, backup, pl.ID); err == nil {
		t.Fatal("corrupt backup")
	}
}

func TestPlanRefusesUnsafeInputs(t *testing.T) {
	src, backup, pl := setup(t)
	ctx := t.Context()
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Apply(c, src, backup, pl.ID, false); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(src, "tests", "outside")
		if err := os.Symlink(backup, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Preview(ctx, src); err == nil {
			t.Fatal("followed link")
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(src, "tests", "РУЧНАЯ.txt")
		if _, err := os.Lstat(other); os.IsNotExist(err) {
			file(t, other, "other")
			if _, err := Preview(ctx, src); err == nil {
				t.Fatal("accepted path collision")
			}
			if err := os.Remove(other); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, bad := range []string{strings.Replace(axes, "version=1", "version=99", 1), strings.Replace(axes, "positive=D", "extra=D", 1), strings.Replace(axes, "positive=D", "positive=D extra=C", 1)} {
		file(t, filepath.Join(src, project.FileName), bad)
		if _, err := Preview(ctx, src); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestInterruptedUpgrade(t *testing.T) {
	if point := os.Getenv("AEGO_TEST_UPGRADE_POINT"); point != "" {
		_, err := apply(t.Context(), os.Getenv("AEGO_TEST_UPGRADE_ROOT"), os.Getenv("AEGO_TEST_UPGRADE_BACKUP"), os.Getenv("AEGO_TEST_UPGRADE_ID"), os.Getenv("AEGO_TEST_UPGRADE_BACK") == "yes", func(s string) {
			if s == point {
				os.Exit(87)
			}
		})
		t.Fatal("did not interrupt", err)
	}
	src, backup, plan := setup(t)
	interruptAtCheckpoints(t, src, backup, plan, "")
}

func interruptAtCheckpoints(t *testing.T, src, backup string, plan *Plan, version string) {
	t.Helper()
	for _, point := range []string{"validated", "before-intent", "marked", "intent", "before-publish", "published", "before-commit", "recorded", "committed"} {
		for _, op := range []string{"apply", "rollback"} {
			t.Run(op+"/"+point, func(t *testing.T) {
				back, flag, target := op == "rollback", "no", "upgraded"
				if back {
					flag, target = "yes", "original"
				}
				cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInterruptedUpgrade$")
				cmd.Env = append(os.Environ(), "AEGO_TEST_UPGRADE_POINT="+point, "AEGO_TEST_UPGRADE_ROOT="+src, "AEGO_TEST_UPGRADE_BACKUP="+backup, "AEGO_TEST_UPGRADE_ID="+plan.ID, "AEGO_TEST_UPGRADE_BACK="+flag)
				out, err := cmd.CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 87 {
					t.Fatalf("child %v: %s", err, out)
				}
				expected := "original"
				if back != (point == "published" || point == "before-commit" || point == "recorded" || point == "committed") {
					expected = "upgraded"
				}
				wantPending := ""
				if point != "validated" && point != "before-intent" && point != "committed" {
					wantPending = op
				}
				if s, err := Inspect(t.Context(), src, backup, plan.ID); err != nil || s.State != expected || s.Pending != wantPending {
					t.Fatalf("torn write %v %v", s, err)
				}
				if wantPending != "" {
					if _, err := NeedsReview(src); !errors.Is(err, project.ErrUpgradePending) {
						t.Fatal("launcher missed interruption", err)
					}
					p, err := project.Load(src)
					if err != nil {
						t.Fatal(err)
					}
					if pl, err := pipeline.Open(p, nil, log.Nop()); !errors.Is(err, project.ErrUpgradePending) {
						if pl != nil {
							pl.Close()
						}
						t.Fatal("import opened interrupted project", err)
					}
					if _, err := Apply(t.Context(), src, backup, plan.ID, !back); err == nil {
						t.Fatal("operation reversed before recovery")
					}
				}
				if version != "" {
					t.Logf("upgrade %s/%s/first/%s checked", version, op, point)
				}
				for range 2 {
					if s, err := Apply(t.Context(), src, backup, plan.ID, back); err != nil || s.State != target || s.Pending != "" {
						t.Fatal(s, err)
					}
					if err := project.CheckUpgrade(src); err != nil {
						t.Fatal(err)
					}
					if err := verifyInputs(t.Context(), src, plan, !back); err != nil {
						t.Fatal(err)
					}
				}
				if version != "" {
					t.Logf("upgrade %s/%s/restart/%s checked", version, op, point)
				}
			})
			if t.Failed() {
				return
			}
		}
	}
}

func TestLaunchReviewAndReadOnly(t *testing.T) {
	src, _, _ := setup(t)
	if need, err := NeedsReview(src); !need || err != nil {
		t.Fatal(need, err)
	}
	if err := os.Chmod(filepath.Join(src, project.FileName), 0444); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Join(src, project.FileName), 0600)
	plan, err := Preview(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(filepath.Dir(src), "read-only")
	if err := Backup(t.Context(), src, backup, plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(t.Context(), src, backup, plan.ID, false); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(backup, "apply.pending")); !os.IsNotExist(err) {
		t.Fatal("unexpected journal", err)
	}
	dest := filepath.Join(filepath.Dir(src), "updated")
	if err := Copy(t.Context(), src, dest, plan.ID); err != nil {
		t.Fatal(err)
	}
	if need, err := NeedsReview(dest); need || err != nil {
		t.Fatal(need, err)
	}
}

func TestBackupBeforeTypeAnnotations(t *testing.T) {
	src, dest, pl := setup(t)
	pl.Format = 1
	for _, step := range pl.Steps {
		for i := range step.Changes {
			step.Changes[i].BeforeType, step.Changes[i].AfterType = "", ""
		}
	}
	if err := pl.seal(); err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal(pl)
	if err != nil {
		t.Fatal(err)
	}
	file(t, filepath.Join(dest, "plan.json"), string(manifest))
	for _, back := range []bool{false, true} {
		if _, err := Apply(t.Context(), src, dest, pl.ID, back); err != nil {
			t.Fatal(err)
		}
		if err := verifyInputs(t.Context(), src, pl, !back); err != nil {
			t.Fatal(err)
		}
	}
	file(t, filepath.Join(dest, "plan.json"), strings.Replace(string(manifest), "radio", "edited", 1))
	if _, err := Verify(t.Context(), dest, pl.ID); err == nil {
		t.Fatal("accepted modified legacy manifest")
	}
	t.Log("format migration/legacy checked")
}

func TestMigrationFormats(t *testing.T) {
	src, backup, plan := setup(t)
	ctx := t.Context()
	got, err := Verify(ctx, backup, plan.ID)
	if err != nil || got.Format != 2 || got.ID != plan.ID {
		t.Fatal(got, err)
	}
	t.Log("format migration/current checked")
	path := filepath.Join(backup, "plan.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, before, after string
		code                errs.Code
	}{
		{"unknown", `"format":2`, `"format":99`, errs.FormatVersion},
		{"damaged", plan.Before, "broken", errs.FormatInvalid},
		{"truncated", "}", "", errs.FormatInvalid},
	} {
		file(t, path, strings.Replace(string(raw), tc.before, tc.after, 1))
		dest := filepath.Join(filepath.Dir(src), "restored")
		if err := RestoreCopy(ctx, backup, dest, plan.ID); !errs.Has(err, tc.code) {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if _, err := os.Lstat(dest); !os.IsNotExist(err) {
			t.Fatal("restore changed destination", err)
		}
		if err := verifyInputs(ctx, src, plan, false); err != nil {
			t.Fatal(err)
		}
		t.Logf("format migration/%s checked", tc.name)
	}
}

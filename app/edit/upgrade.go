//go:build !js

package edit

import (
	"context"
	"errors"
	"fmt"
	"os"

	"go.akarpov.ru/aego/app/projects/upgrade"
	"go.akarpov.ru/aego/editor/shell/launcher"
	"go.akarpov.ru/aego/project"
)

func upgradeProject(ctx context.Context, req launcher.UpgradeRequest) (launcher.UpgradePlan, error) {
	var out launcher.UpgradePlan
	if _, managed, err := (launcherRemote{}).existingProject(req.Root); err != nil || managed {
		return out, err
	}
	switch req.Action {
	case launcher.ReviewProject:
		if !req.Explicit {
			required, err := upgrade.NeedsReview(req.Root)
			if err != nil || !required {
				return out, err
			}
		}
		p, err := upgrade.Preview(ctx, req.Root)
		if err != nil {
			return out, err
		}
		out.ID, out.Inputs, out.BackupBytes, out.CopyBytes = p.ID, len(p.Inputs), p.BackupBytes, p.CopyBytes
		for _, in := range p.Inputs {
			if in.Path == project.FileName {
				out.ReadOnly = in.Mode.Perm()&0222 == 0
			}
		}
		for _, s := range p.Steps {
			out.Rows = append(out.Rows, fmt.Sprintf("%s · %s  v%d → v%d  (project.aego:%d)", s.Owner, s.ID, s.From, s.To, s.Line))
			for _, c := range s.Changes {
				left, right := c.Before, c.After
				if c.Kind == "add" {
					left = "—"
				}
				if c.Kind == "remove" {
					right = "—"
				}
				out.Rows = append(out.Rows, fmt.Sprintf("    %s   %s → %s", c.Path, left, right))
			}
		}
		return out, nil
	case launcher.CopyProject:
		return out, upgrade.Copy(ctx, req.Root, req.Destination, req.ID)
	case launcher.RestoreProject:
		return out, upgrade.RestoreCopy(ctx, req.Backup, req.Destination, req.ID)
	case launcher.ApplyProject, launcher.RollbackProject:
		back := req.Action == launcher.RollbackProject
		if !back {
			if _, err := os.Lstat(req.Backup); os.IsNotExist(err) {
				if err := upgrade.Backup(ctx, req.Root, req.Backup, req.ID); err != nil {
					return out, err
				}
			} else if err != nil {
				return out, err
			}
		}
		_, err := upgrade.Apply(ctx, req.Root, req.Backup, req.ID, back)
		return out, err
	default:
		return out, errors.New("unknown project operation")
	}
}

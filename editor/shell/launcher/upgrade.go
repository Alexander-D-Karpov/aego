package launcher

import (
	"context"
	"path/filepath"

	"go.akarpov.ru/aego/core/mathx"
	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/platform/input"
	"go.akarpov.ru/aego/ui/core"
	"go.akarpov.ru/aego/ui/widgets"
)

type UpgradeAction uint8

const (
	ReviewProject UpgradeAction = iota
	CopyProject
	ApplyProject
	RollbackProject
	RestoreProject
)

type UpgradeRequest struct {
	Root, ID, Destination, Backup string
	Action                        UpgradeAction
	Explicit                      bool
}

type UpgradePlan struct {
	Resume                 UpgradeAction
	Backup                 string
	ID                     string
	Rows                   []string
	Inputs                 int
	BackupBytes, CopyBytes int64
	ReadOnly               bool
}
type UpgradeService func(context.Context, UpgradeRequest) (UpgradePlan, error)

type upgradeReply struct {
	plan UpgradePlan
	err  error
}
type upgradeJob struct {
	req      UpgradeRequest
	cancel   context.CancelFunc
	done     chan upgradeReply
	stopping bool
}
type upgradeReview struct {
	root                     string
	plan                     UpgradePlan
	job                      *upgradeJob
	err, backup, copyPath    string
	applied, confirm, failed bool
	offset                   float32
	choice                   int
}

func (r *upgradeReview) start(service UpgradeService, req UpgradeRequest) {
	if r.job != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &upgradeJob{req: req, cancel: cancel, done: make(chan upgradeReply, 1)}
	r.job = job
	r.err, r.choice, r.confirm = "", 0, false
	go func() {
		plan, err := service(ctx, req)
		job.done <- upgradeReply{plan, err}
	}()
}

func (l *Launcher) selectLocal(path string) {
	l.review = nil
	l.err, l.result, l.resultEntry, l.resultRemote = "", path, "", false
}

// ProjectReview reports the active local review without exposing the worker or mutable plan.
func (l *Launcher) ProjectReview() (root string, working bool, problem string) {
	if r := l.review; r != nil {
		return r.root, r.job != nil, r.err
	}
	return "", false, ""
}

func (l *Launcher) pollReview() {
	r := l.review
	if r == nil || r.job == nil {
		return
	}
	j := r.job
	select {
	case out := <-j.done:
		r.job = nil
		j.cancel()
		if j.stopping && j.req.Action == ReviewProject {
			l.review = nil
			return
		}
		if out.err != nil {
			r.err = out.err.Error()
			if j.req.Action == ApplyProject || j.req.Action == RollbackProject {
				r.failed = true
			}
			if j.req.Action == ReviewProject {
				r.plan = UpgradePlan{}
			}
			return
		}
		r.failed = false
		switch j.req.Action {
		case ReviewProject:
			if out.plan.ID == "" {
				l.selectLocal(r.root)
				return
			}
			r.plan = out.plan
			r.offset = 0
			tail := out.plan.ID[:min(10, len(out.plan.ID))]
			r.backup = r.root + ".backup-" + tail
			if out.plan.Backup != "" {
				r.backup = out.plan.Backup
			}
			r.copyPath = r.root + ".updated-" + tail
		case ApplyProject:
			r.plan.Resume = 0
			r.applied = true
		case RollbackProject:
			if r.plan.Resume == RollbackProject {
				r.start(l.opt.Upgrade, UpgradeRequest{Root: r.root, Action: ReviewProject, Explicit: true})
			}
			r.applied = false
		case CopyProject, RestoreProject:
			if !j.stopping {
				l.selectLocal(j.req.Destination)
			} else {
				r.err = j.req.Destination
			}
		}
	default:
	}
}

func (l *Launcher) drawReview(ui *core.Context, area mathx.Rect) {
	l.pollReview()
	r := l.review
	if r == nil {
		return
	}
	cur := ui.Cursor()
	cur.W = max(1, min(area.W-40, 860))
	cur.X = area.X + (area.W-cur.W)/2
	cur.Y = area.Y + 18
	row := ui.Theme.RowHeight
	title := cur.Next(0)
	widgets.IconIn(ui, mathx.Rect{X: title.X, Y: title.Y, W: row, H: row}, "panel.diff", ui.Theme.Text)
	title.X += row + 6
	title.W -= row + 6
	ui.TextIn(title, widgets.Elide(ui, filepath.Base(r.root)+" / project.aego", title.W), ui.Theme.Text, core.AlignLeft)
	if j := r.job; j != nil {
		widgets.LabelWrapped(ui, i18n.Tr("launcher.upgrade.checking", "Checking project files…"), true)
		if j.stopping {
			widgets.LabelDim(ui, i18n.Tr("launcher.upgrade.stopping", "Finishing the current operation…"))
			return
		}
		if widgets.Button(ui, i18n.Tr("launcher.remote.cancel", "Cancel")) || ui.KeyPressed(input.KeyEscape) {
			j.stopping = true
			j.cancel()
		}
		return
	}
	if r.err != "" {
		widgets.LabelWrapped(ui, shortError(r.err), false)
	}
	if r.plan.ID != "" {
		widgets.LabelWrapped(ui, i18n.Tr("launcher.upgrade.size", "{files} files · backup {backup} KiB · copy {copy} KiB", i18n.Int("files", int64(r.plan.Inputs)), i18n.Int("backup", (r.plan.BackupBytes+1023)/1024), i18n.Int("copy", (r.plan.CopyBytes+1023)/1024)), true)
		if r.plan.Resume != 0 {
			widgets.LabelWrapped(ui, i18n.Tr("launcher.upgrade.interrupted", "The last project update was interrupted. Check the backup location before continuing."), false)
		}
		if r.confirm || r.applied || r.failed || r.plan.Resume != 0 {
			widgets.LabelWrapped(ui, r.backup, true)
		}
		if r.applied {
			widgets.LabelWrapped(ui, i18n.Tr("launcher.upgrade.done", "Project updated. The backup is kept until you remove it."), false)
		}
		if len(r.plan.Rows) == 0 && r.plan.Resume == 0 && !r.applied {
			widgets.LabelWrapped(ui, i18n.Tr("launcher.upgrade.compatible", "This project already uses the current settings format."), false)
		}
		if len(r.plan.Rows) > 0 {
			height := max(row, min(11*row, area.Y+area.H-cur.Y-row*8-38))
			box := cur.Next(height)
			ui.Rect(box, ui.Theme.PanelAlt)
			widgets.VirtualList(ui, ui.ID("project.review"), box, len(r.plan.Rows), row, &r.offset, func(i int, line mathx.Rect) {
				line.X += 6
				line.W -= 12
				label := r.plan.Rows[i]
				ui.TextIn(line, widgets.Elide(ui, label, line.W), ui.Theme.Text, core.AlignLeft)
				id := core.IDSeq(ui.ID("project.change"), i)
				if ui.MouseOver(id, line) {
					widgets.Tooltip(ui, id, label)
				}
			})
			if ui.KeyRepeat(input.KeyPageDown) {
				r.offset += height
			}
			if ui.KeyRepeat(input.KeyPageUp) {
				r.offset -= height
			}
		}
	}
	l.reviewButtons(ui, r)
}

func shortError(s string) string {
	if len(s) <= 240 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= 240 {
		return s
	}
	return string(runes[:240]) + "…"
}

func (l *Launcher) reviewButtons(ui *core.Context, r *upgradeReview) {
	type action struct {
		label string
		run   func()
	}
	var buttons []action
	add := func(label string, run func()) { buttons = append(buttons, action{label, run}) }
	start := func(op UpgradeAction) {
		dest := r.copyPath
		if op == RestoreProject {
			dest = r.root + ".restored-" + r.plan.ID[:min(10, len(r.plan.ID))]
		}
		r.start(l.opt.Upgrade, UpgradeRequest{Root: r.root, ID: r.plan.ID, Destination: dest, Backup: r.backup, Action: op, Explicit: true})
	}
	cancel := func() {
		if r.confirm {
			r.confirm = false
			r.choice = 0
			return
		}
		l.review = nil
	}
	if ui.KeyPressed(input.KeyEscape) {
		cancel()
		return
	}
	switch {
	case r.confirm:
		add(i18n.Tr("launcher.remote.cancel", "Cancel"), cancel)
		add(i18n.Tr("launcher.upgrade.commit", "Back up and update this project"), func() { start(ApplyProject) })
	case r.failed:
		add(i18n.Tr("launcher.upgrade.restore", "Restore original files to a new folder"), func() { start(RestoreProject) })
	case r.plan.Resume == ApplyProject || r.plan.Resume == RollbackProject:
		add(i18n.Tr("launcher.remote.cancel", "Cancel"), cancel)
		if r.plan.Resume == ApplyProject {
			add(i18n.Tr("launcher.upgrade.resume", "Resume update"), func() { start(ApplyProject) })
		} else {
			add(i18n.Tr("launcher.upgrade.resumeUndo", "Resume rollback"), func() { start(RollbackProject) })
		}
		add(i18n.Tr("launcher.upgrade.restore", "Restore original files to a new folder"), func() { start(RestoreProject) })
	case r.applied:
		add(i18n.Tr("launcher.open", "Open"), func() { l.selectLocal(r.root) })
		add(i18n.Tr("launcher.upgrade.undo", "Roll back the update"), func() { start(RollbackProject) })
	case r.plan.ID != "":
		add(i18n.Tr("launcher.upgrade.keep", "Open without changing the format"), func() { l.selectLocal(r.root) })
		if len(r.plan.Rows) > 0 {
			add(i18n.Tr("launcher.upgrade.copy", "Update and open a copy"), func() { start(CopyProject) })
			if !r.plan.ReadOnly {
				add(i18n.Tr("launcher.upgrade.apply", "Update this project…"), func() { r.confirm = true; r.choice = 0 })
			}
		}
	}
	if !r.confirm && (r.plan.Resume == 0 || r.failed) {
		if r.err != "" && !r.applied {
			add(i18n.Tr("launcher.upgrade.recheck", "Check again"), func() { start(ReviewProject) })
		}
		add(i18n.Tr("launcher.remote.cancel", "Cancel"), cancel)
	}
	moved := ui.KeyPressed(input.KeyTab) || ui.KeyPressed(input.KeyDown) || ui.KeyPressed(input.KeyUp)
	if ui.KeyPressed(input.KeyTab) || ui.KeyPressed(input.KeyDown) {
		r.choice++
	}
	if ui.KeyPressed(input.KeyUp) {
		r.choice--
	}
	r.choice = (r.choice + len(buttons)) % len(buttons)
	for i, a := range buttons {
		rect := ui.Cursor().Next(0)
		if widgets.ButtonRect(ui, ui.ID(a.label), rect, widgets.Elide(ui, a.label, rect.W-8)) || i == r.choice && !moved && ui.KeyPressed(input.KeyEnter) {
			a.run()
			return
		}
		if i == r.choice {
			ui.Rect(mathx.Rect{X: rect.X, Y: rect.Y, W: 3, H: rect.H}, ui.Theme.Text)
		}
	}
}

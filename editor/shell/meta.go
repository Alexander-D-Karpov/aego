package shell

import (
	"strconv"
	"strings"

	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/editor/core/command"
	"go.akarpov.ru/aego/editor/core/context"
	"go.akarpov.ru/aego/engine/i18n"
)

const CommandRepairMeta = "assets.repair_meta"

func (a *App) registerMeta() error {
	pl := a.opt.Pipeline
	if pl == nil {
		return nil
	}
	return a.ctx.Commands.Register(command.Desc{
		ID: CommandRepairMeta, Name: "Repair Meta Files…", Category: "Assets", Order: 300,
		Enabled: func() bool {
			l, _ := pl.MetaIssues()
			return !pl.Shared() && len(pipeline.RepairableMetadata(l)) > 0
		},
		Run: a.repairMeta,
	})
}

func (a *App) repairMeta() error {
	pl := a.opt.Pipeline
	list, _ := pl.MetaIssues()
	issues := pipeline.RepairableMetadata(list)
	if len(issues) == 0 {
		return nil
	}
	var b strings.Builder
	for i, is := range issues {
		if i == 8 {
			b.WriteString("and " + strconv.Itoa(len(issues)-i) + " more")
			break
		}
		b.WriteString(is.Action() + "\n")
	}
	a.ctx.Ask(context.Question{
		Title:   i18n.Tr("editor.shell.repair_meta_files", "Repair meta files"),
		Message: b.String(),
		Buttons: []string{i18n.Tr("editor.shell.repair", "Repair"), i18n.Tr("editor.shell.cancel", "Cancel")},
		Then: func(choice int) {
			if choice != 0 {
				return
			}
			n, err := pl.Repair(issues)
			a.ctx.AssetRev++
			if err != nil {
				a.ctx.Notify(context.LevelError, err.Error())
				return
			}
			a.ctx.Notify(context.LevelInfo, i18n.Note("editor.shell.repaired_n_meta_issue_s", "Repaired {n} meta issue(s)", i18n.Str("n", strconv.Itoa(n))))
		},
	})
	return nil
}

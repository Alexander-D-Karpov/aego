package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"go.akarpov.ru/aego/app/projects/upgrade"
	"go.akarpov.ru/aego/engine/i18n"
)

func cmdUpgrade(args []string) int {
	usage := func() int {
		fmt.Fprintln(os.Stderr, i18n.Tr("cli.upgrade.help", "aego project upgrade plan <project>\naego project upgrade copy|backup <project> <destination> <plan-id>\naego project upgrade verify <backup> <plan-id>\naego project upgrade status|apply|rollback <project> <backup> <plan-id>\naego project upgrade restore <backup> <destination> <plan-id>"))
		return 2
	}
	if len(args) < 2 {
		code := usage()
		if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
			return 0
		}
		return code
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	var result any
	var err error
	op, path := args[0], args[1]
	switch {
	case op == "plan" && len(args) == 2:
		result, err = upgrade.Preview(ctx, path)
	case op == "verify" && len(args) == 3:
		result, err = upgrade.Verify(ctx, path, args[2])
	case len(args) == 4:
		dest, id := args[2], args[3]
		result = map[string]string{"id": id, "directory": dest, "operation": op}
		switch op {
		case "backup":
			err = upgrade.Backup(ctx, path, dest, id)
		case "copy":
			err = upgrade.Copy(ctx, path, dest, id)
		case "restore":
			err = upgrade.RestoreCopy(ctx, path, dest, id)
		case "status":
			result, err = upgrade.Inspect(ctx, path, dest, id)
		case "apply", "rollback":
			result, err = upgrade.Apply(ctx, path, dest, id, op == "rollback")
		default:
			return usage()
		}
	default:
		return usage()
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	if err != nil {
		return fail(err)
	}
	if err = json.NewEncoder(os.Stdout).Encode(result); err != nil {
		return fail(err)
	}
	return 0
}

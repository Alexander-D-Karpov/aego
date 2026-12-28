package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/engine/i18n"
)

func cmdContent(args []string) int {
	usage := func() int {
		fmt.Fprintln(os.Stderr, i18n.Tr("cli.content.help", "aego content catalog|verify <data>\naego content diff <old-data> <new-data>\naego content stage <data> <store> <revision> [quota-bytes]\naego content fetch <url> <store> <revision> [quota-bytes]\naego content status <store>\naego content confirm|rollback <store> <revision>"))
		return 2
	}
	if len(args) < 2 {
		usage()
		if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
			return 0
		}
		return 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	var v any
	var err error
	switch {
	case args[0] == "catalog" && len(args) == 2:
		v, err = content.Inspect(ctx, args[1])
	case args[0] == "verify" && len(args) == 2:
		v, err = content.Verify(ctx, args[1])
	case args[0] == "diff" && len(args) == 3:
		var prev, next *content.Catalog
		prev, err = content.Verify(ctx, args[1])
		if err == nil {
			next, err = content.ReadCatalog(args[2])
		}
		if err == nil {
			v, err = content.Compare(prev, next)
		}
	case (args[0] == "stage" || args[0] == "fetch") && (len(args) == 4 || len(args) == 5):
		quota := content.DefaultQuota
		if len(args) == 5 {
			quota, err = strconv.ParseInt(args[4], 10, 64)
			if err != nil || quota < 1 {
				return usage()
			}
		}
		stage := content.Stage
		if args[0] == "fetch" {
			stage = content.Fetch
		}
		v, err = stage(ctx, args[1], args[2], args[3], quota)
	case args[0] == "status" && len(args) == 2:
		v, err = content.Status(args[1])
	case (args[0] == "confirm" || args[0] == "rollback") && len(args) == 3:
		v, err = content.Select(ctx, args[1], args[2], args[0] == "rollback")
	default:
		return usage()
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	if err != nil {
		return fail(err)
	}
	if err = json.NewEncoder(os.Stdout).Encode(v); err != nil {
		return fail(err)
	}
	return 0
}

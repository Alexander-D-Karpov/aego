package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"time"

	"go.akarpov.ru/aego/app/export/content"
	"go.akarpov.ru/aego/engine/i18n"
)

func cmdContent(args []string) int {
	usage := func() int {
		fmt.Fprintln(os.Stderr, i18n.Tr("cli.content.help", "aego content catalog|verify <data>\naego content diff <old-data> <new-data>\naego content stage <data> <store> <revision> [quota-bytes]\naego content fetch <url> <store> <revision> [quota-bytes] [--progress]\naego content status <store>\naego content cache <store>\naego content pin|unpin <store> <revision>\naego content remove <store> <name>\naego content confirm|rollback <store> <revision>"))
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
	var progress io.Writer
	if args[0] == "fetch" && args[len(args)-1] == "--progress" {
		args = args[:len(args)-1]
		progress = os.Stderr
	}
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
		if args[0] == "fetch" {
			v, err = fetchContent(ctx, args[1], args[2], args[3], quota, progress)
		} else {
			v, err = content.Stage(ctx, args[1], args[2], args[3], quota)
		}
	case args[0] == "cache" && len(args) == 2:
		v, err = content.Cache(ctx, args[1])
	case (args[0] == "pin" || args[0] == "unpin") && len(args) == 3:
		keep := args[0] == "pin"
		err = content.Pin(ctx, args[1], args[2], keep)
		v = map[string]any{"revision": args[2], "pinned": keep}
	case args[0] == "remove" && len(args) == 3:
		err = content.RemoveCached(ctx, args[1], args[2])
		v = map[string]string{"removed": args[2]}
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

func fetchContent(ctx context.Context, location, store, revision string, quota int64, progress io.Writer) (content.Result, error) {
	if err := ctx.Err(); err != nil {
		return content.Result{}, err
	}
	q := content.NewQueue(store)
	defer q.Close()
	req, err := q.Request(location, revision, quota, content.Foreground)
	if err != nil {
		return content.Result{}, err
	}
	if progress == nil {
		return req.Wait(ctx)
	}
	encoder := json.NewEncoder(progress)
	timer := time.NewTicker(200 * time.Millisecond)
	defer timer.Stop()
	var last content.Progress
	for {
		p := req.Progress()
		if p != last {
			if err := encoder.Encode(p); err != nil {
				return content.Result{}, err
			}
			last = p
		}
		switch p.Phase {
		case content.Failed, content.Cancelled, content.Ready:
			return req.Wait(ctx)
		}
		select {
		case <-ctx.Done():
			return req.Wait(ctx)
		case <-timer.C:
		case <-req.Done():
		}
	}
}

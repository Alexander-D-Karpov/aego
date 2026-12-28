package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"

	"go.akarpov.ru/aego/engine/i18n"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/project/diagnostics"
	"go.akarpov.ru/aego/project/diagnostics/native"
	"go.akarpov.ru/aego/project/diagnostics/summary"
)

// Read summaries without booting the project, even when its scripts no longer build.
func cmdCrash(args []string) int {
	usage := func() {
		fmt.Fprintln(os.Stderr, i18n.Tr("cli.crash.help", "aego crash provider\naego crash verify-core <pid> <core> <executable> <symbols>\naego crash list [--project dir]\naego crash preview <id> [--project dir]\naego crash export <id> <digest> [--project dir]\naego crash remove <id> [confirmation] [--project dir]"))
	}
	if len(args) == 0 {
		usage()
		return 2
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		usage()
		return 0
	}
	verb := args[0]
	dir := "."
	var pos []string
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--project":
			i++
			if i == len(args) {
				usage()
				return 2
			}
			dir = args[i]
		case "--json":
		default:
			pos = append(pos, args[i])
		}
	}
	n := len(pos)
	if !(verb == "provider" && n == 0 || verb == "verify-core" && n == 4 || verb == "list" && n == 0 || verb == "preview" && n == 1 || verb == "export" && n == 2 || verb == "remove" && (n == 1 || n == 2)) {
		usage()
		return 2
	}
	write := func(v any) int {
		if err := json.NewEncoder(os.Stdout).Encode(v); err != nil {
			return fail(err)
		}
		return 0
	}
	if verb == "provider" {
		return write(native.Detect())
	}
	if verb == "verify-core" {
		pid, err := strconv.Atoi(pos[0])
		if err != nil || pid <= 0 {
			usage()
			return 2
		}
		result, err := native.VerifyELF(pid, pos[1], pos[2], pos[3])
		if err != nil {
			return fail(err)
		}
		return write(result)
	}
	root, err := project.Find(dir)
	if err != nil {
		return fail(err)
	}
	if verb == "list" {
		return write(summary.Catalog(root))
	}
	r, err := diagnostics.Find(root, pos[0])
	if err != nil {
		return fail(err)
	}
	if verb == "remove" {
		if n == 1 {
			digest, err := r.Removal(root)
			if err != nil {
				return fail(err)
			}
			return write(map[string]string{"id": r.ID, "confirmation": digest})
		}
		if err := r.Remove(root, pos[1]); err != nil {
			return fail(err)
		}
		return write(map[string]string{"removed": r.ID})
	}
	p, err := summary.Preview(r)
	if err != nil {
		return fail(err)
	}
	if verb == "preview" {
		return write(p.Review(r.ID))
	}
	if pos[1] != p.Digest() {
		return fail(errors.New("review the current ZIP digest before exporting"))
	}
	path, err := p.Save(root)
	if err != nil {
		return fail(err)
	}
	return write(map[string]string{"id": r.ID, "digest": p.Digest(), "path": path})
}

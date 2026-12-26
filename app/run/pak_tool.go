package run

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"go.akarpov.ru/aego/app/assembly"
	"go.akarpov.ru/aego/asset"
	"go.akarpov.ru/aego/asset/pipeline"
	"go.akarpov.ru/aego/core/ids"
	"go.akarpov.ru/aego/core/log"
	"go.akarpov.ru/aego/project"
	"go.akarpov.ru/aego/runtime/bundle"
	"go.akarpov.ru/aego/sdk"
	"go.akarpov.ru/aego/vfs/pakfs"
)

func pakTool(p *project.Project, args []string, stdout, stderr io.Writer, mods ...sdk.Module) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: --tool pak list|info|verify|extract|report <file.aepak> [outDir]")
		return 2
	}
	sub := args[0]
	if sub == "report" {
		return bundleReportTool(p, stdout, stderr, mods)
	}
	if len(args) < 2 {
		fmt.Fprintf(stderr, "pak %s requires a .aepak file path\n", sub)
		return 2
	}
	pakPath := args[1]
	f, err := os.Open(pakPath)
	if err != nil {
		fmt.Fprintln(stderr, "pak:", err)
		return 1
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		fmt.Fprintln(stderr, "pak:", err)
		return 1
	}
	arch, err := pakfs.Open(f, st.Size())
	if err != nil {
		fmt.Fprintln(stderr, "pak:", err)
		return 1
	}

	switch sub {
	case "list":
		for _, e := range arch.Entries {
			fmt.Fprintf(stdout, "%-12s  %8d -> %8d B  %s  %s\n",
				e.Kind, e.UncompressedSize, e.CompressedSize, e.AssetID.Short(), e.Path)
		}
		return 0
	case "info":
		var compTotal, uncompTotal uint64
		for _, e := range arch.Entries {
			compTotal += e.CompressedSize
			uncompTotal += e.UncompressedSize
		}
		info := map[string]any{
			"version":           arch.Version,
			"entries":           len(arch.Entries),
			"compressedBytes":   compTotal,
			"uncompressedBytes": uncompTotal,
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(info)
		return 0
	case "verify":
		if err := arch.VerifyAll(); err != nil {
			fmt.Fprintln(stderr, "pak verify failed:", err)
			return 1
		}
		fmt.Fprintf(stdout, "pak verify: ok (%d entries)\n", len(arch.Entries))
		return 0
	case "extract":
		if len(args) < 3 {
			fmt.Fprintln(stderr, "pak extract requires an output directory")
			return 2
		}
		outDir := args[2]
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			fmt.Fprintln(stderr, "pak extract:", err)
			return 1
		}
		root, err := os.OpenRoot(outDir)
		if err != nil {
			fmt.Fprintln(stderr, "pak extract:", err)
			return 1
		}
		defer root.Close()
		for _, e := range arch.Entries {
			data, err := arch.ReadEntry(e.Path)
			if err != nil {
				fmt.Fprintln(stderr, "pak extract:", err)
				return 1
			}
			dir := filepath.Dir(filepath.FromSlash(e.Path))
			if dir != "." && dir != "" {
				if err := root.MkdirAll(dir, 0o755); err != nil {
					fmt.Fprintln(stderr, "pak extract:", err)
					return 1
				}
			}
			wf, err := root.OpenFile(filepath.FromSlash(e.Path), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
			if err != nil {
				fmt.Fprintln(stderr, "pak extract:", err)
				return 1
			}
			_, werr := wf.Write(data)
			cerr := wf.Close()
			if werr != nil || cerr != nil {
				fmt.Fprintln(stderr, "pak extract: write failed")
				return 1
			}
		}
		return 0
	default:
		fmt.Fprintf(stderr, "unknown pak command %q\n", sub)
		return 2
	}
}

func bundleReportTool(p *project.Project, stdout, stderr io.Writer, mods []sdk.Module) int {
	if p == nil {
		fmt.Fprintln(stderr, "pak report requires a project")
		return 2
	}
	reg, err := ScriptBindings(p, assembly.Options{}, mods...)
	if err != nil {
		fmt.Fprintln(stderr, "pak report:", err)
		return 1
	}
	ws, err := toolWorkspace(p, reg, false)
	if err != nil {
		fmt.Fprintln(stderr, "pak report:", err)
		return 1
	}
	imps, err := Importers(ws)
	if err != nil {
		fmt.Fprintln(stderr, "pak report:", err)
		return 1
	}
	pl, err := pipeline.Open(p, imps, log.Nop())
	if err != nil {
		fmt.Fprintln(stderr, "pak report:", err)
		return 1
	}
	defer pl.Close()
	if _, _, err := pl.Scan(); err != nil {
		fmt.Fprintln(stderr, "pak report:", err)
		return 1
	}
	batch, err := pl.ImportAll()
	if err != nil {
		fmt.Fprintln(stderr, "pak report:", err)
		return 1
	}
	if len(batch.Failed) > 0 {
		for id, problem := range batch.Failed {
			fmt.Fprintf(stderr, "pak report: %s: %v\n", id, problem)
		}
		return 1
	}
	idx := pl.Index()
	var lazy []ids.AssetID
	idx.Each(func(e *asset.Entry) {
		if e.Kind == asset.ArtScene && e.ID != p.MainScene && !e.Missing {
			lazy = append(lazy, e.ID)
		}
	})
	plan := bundle.BuildPlan(idx, p.MainScene, lazy)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(plan); err != nil {
		fmt.Fprintln(stderr, "pak report:", err)
		return 1
	}
	return 0
}

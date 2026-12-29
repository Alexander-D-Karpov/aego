// Package pkgpolicy shares the player dependency rules between depcheck and game export.
package pkgpolicy

import "strings"

func CompilerOnly() []string {
	return []string{
		"script/token", "script/lexer", "script/ast", "script/parser", "script/types", "script/resolver",
		"script/checker", "script/asm", "script/compiler", "script/harness",
		"script/workspace", "script/langsvc", "script/debugger",
	}
}

// Forbidden lists packages excluded from a standalone player.
func Forbidden() []string {
	return append(CompilerOnly(), "modules/art/document/...", "render/shaderx", "asset/pipeline", "asset/importers/...", "project", "project/...", "editor/...",
		"app", "app/agent/...", "app/agentui/...", "app/bootstrap", "app/docstool", "app/docsview/...", "app/edit", "app/edit/...", "app/export", "app/export/...", "app/playground",
		"app/projects", "app/projects/upgrade", "app/run", "app/supervise", "app/assembly/editors", "app/assembly/playground",
		"engine/docs", "engine/docs/...", "cmd/aego", "cmd/aego-editor", "cmd/aego-playground", "cmd/sandbox",
		"demos/...", "tests/...", "tools/...", "examples/...",
		"modules/*/editor/...", "modules/*/dev/...", "scene/prefab/author")
}

// Match reports whether p matches pattern: "a/b", "a/...", "..." or "*" per segment.
func Match(pattern, p string) bool {
	if pattern == "..." {
		return true
	}
	if base, ok := strings.CutSuffix(pattern, "/..."); ok {
		return matchSegs(base, p, true)
	}
	return matchSegs(pattern, p, false)
}

func matchSegs(pattern, p string, prefix bool) bool {
	ps, xs := strings.Split(pattern, "/"), strings.Split(p, "/")
	if len(xs) < len(ps) || (!prefix && len(xs) != len(ps)) {
		return false
	}
	for i, s := range ps {
		if s != "*" && s != xs[i] {
			return false
		}
	}
	return true
}

func Matches(patterns []string, p string) bool {
	for _, pat := range patterns {
		if Match(pat, p) {
			return true
		}
	}
	return false
}

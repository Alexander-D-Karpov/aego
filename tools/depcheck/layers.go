package main

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Layer rules are the allowlists inside low and kernel (ARCHITECTURE §4).
type rule struct {
	pkg      string
	allow    []string
	external []string
}

func with(base []string, more ...string) []string {
	return append(slices.Clone(base), more...)
}

func without(base []string, drop ...string) []string {
	return slices.DeleteFunc(slices.Clone(base), func(s string) bool { return slices.Contains(drop, s) })
}

var scriptDev = []string{
	"core/...", "engine/schema", "format/...",
	"script/abi", "script/source", "script/token", "script/diag", "script/lexer", "script/ast",
	"script/parser", "script/types", "script/resolver", "script/checker", "script/asm",
	"script/compiler", "script/bytecode",
}

var scriptRuntime = []string{
	"core/...", "engine/schema",
	"script/abi", "script/source", "script/diag", "script/bytecode", "script/verify", "script/vm",
}

var scriptCompilerOnly = []string{
	"script/token", "script/lexer", "script/ast", "script/parser", "script/types", "script/resolver",
	"script/checker", "script/asm", "script/compiler", "script/harness",
	"script/workspace", "script/langsvc", "script/debugger",
}

var editorAllow = []string{
	"core/...", "platform", "platform/input", "platform/clip", "gpu", "render", "render/...", "ui/...",
	"engine/schema", "scene", "scene/...", "asset", "asset/...", "format/...", "project", "project/...", "engine", "engine/module", "engine/problems", "engine/docs", "engine/i18n", "engine/recorder", "engine/settings", "engine/settings/settingsui", "editor/...",
	"modules/dataasset/data", "modules/savegame/save", "contracts/persistence", "modules/audio/core/codec/...", "update",
}

var rules = []rule{
	{"core/...", []string{"core/..."}, nil},
	// Authoring core and its wire codec are standalone, not runtime dependencies.
	{"modules/art/document/internal/effects", nil, nil},
	{"modules/art/document", []string{"modules/art/document/internal/effects", "modules/art/document/internal/aseprite"}, nil},
	{"modules/art/document/internal/aseprite", nil, nil},
	{"engine/schema", []string{"core/...", "engine/i18n"}, nil},
	{"format/tileset", []string{"core/...", "format/aetext", "contracts/shapes2d"}, nil},
	{"format/capture", []string{"core/mediatime", "format/matroska"}, nil},
	{"format/sequence", []string{"core/ids", "core/mediatime", "core/curve", "format/aetext"}, nil},
	{"format/dialogue", []string{"core/ids", "core/mediatime", "format/aetext", "format/captions", "format/locales"}, nil},
	{"format/dialogue/recording", []string{"core/ids", "format/dialogue", "format/aetext", "format/locales"}, nil},
	{"format/uidoc", []string{"core/...", "format/aetext"}, nil},
	{"format/locindex", []string{"format/locales", "format/uidoc", "format/dialogue"}, nil},
	{"format/pixelart", []string{"core/...", "format/svg"}, nil},
	{"format/...", []string{"core/...", "engine/schema"}, nil},
	{"platform", []string{"core/...", "platform/input"}, nil},
	{"platform/clip", []string{"core/...", "platform"}, nil},
	{"platform/input", []string{"core/..."}, nil},
	{"platform/sdl", []string{"core/...", "platform", "platform/input"}, nil},
	{"platform/headless", []string{"core/...", "platform", "platform/input"}, nil},
	{"platform/web", []string{"core/...", "platform", "platform/input"}, nil},
	{"gpu", []string{"core/..."}, nil},
	{"gpu/null", []string{"core/...", "gpu"}, nil},
	{"gpu/webgl2", []string{"core/...", "gpu", "gpu/internal/..."}, nil},
	{"gpu/gl33", []string{"core/...", "gpu", "gpu/gl33/...", "gpu/internal/..."}, nil},
	{"gpu/gl33/gl", nil, nil},
	{"gpu/internal/texshadow", []string{"core/...", "gpu"}, nil}, // shared CPU subresource descriptors, no render/asset imports
	{"gpu/internal/...", []string{"core/..."}, nil},
	{"vfs", []string{"core/...", "vfs/osfs"}, nil},
	{"vfs/osfs", []string{"core/..."}, nil},
	{"vfs/exportfs", []string{"core/...", "vfs", "vfs/osfs"}, nil},
	{"vfs/memfs", []string{"core/...", "vfs"}, nil},
	{"vfs/pakfs", []string{"core/...", "asset", "vfs"}, nil},
	{"runtime/bundle", []string{"core/...", "asset", "format/..."}, nil},
	{"runtime/player", []string{"core/...", "app/assembly", "app/assembly/builtin", "app/crash", "asset", "asset/loader",
		"contracts/...", "engine", "engine/...", "format/...", "gpu", "modules/input", "modules/scripting/systems", "platform",
		"render", "render/host", "render/recording", "runtime/bundle", "modules/savegame/save", "scene", "scene/frame", "scene/sceneio", "engine/schema",
		"script/bind", "script/bytecode", "script/runtime", "script/vm", "sdk", "vfs", "vfs/..."}, nil},
	{"app/brand", nil, nil},
	{"app/export", []string{"..."}, nil},
	{"app/export/content", []string{"asset", "runtime/bundle", "runtime/player", "vfs/osfs", "vfs/pakfs"}, nil},
	{"app/export/...", []string{"core/...", "app/export/icon"}, nil},
	{"engine/recorder", []string{"core/..."}, nil},
	{"engine", []string{"core/...", "platform/...", "gpu/...", "vfs/...", "engine/res", "engine/recorder"}, nil},
	{"engine/res", []string{"core/...", "vfs"}, nil},
	{"app/bootstrap", []string{"core/...", "project", "app/proc"}, nil},
	{"render", []string{"core/...", "gpu", "vfs", "render/..."}, nil},
	{"render/host", []string{"core/...", "gpu", "engine", "engine/problems", "render", "render/material", "render/shader"}, nil},
	{"render/recording", []string{"core/mediatime", "format/capture", "format/matroska", "modules/audio/core/codec/wav", "vfs/osfs"}, nil},
	{"render/shader", []string{"core/..."}, nil},
	{"render/shaderx", []string{"core/...", "render/shader"}, nil},
	{"render/text/shaped", []string{"core/...", "gpu", "render/texture", "render/text/internal/typelib/...", "format/fontpack"}, nil},
	{"render/text/internal/typelib/...", []string{"render/text/internal/typelib/..."}, nil},
	{"render/material", []string{"core/...", "gpu", "render/shader", "render/texture"}, nil}, // never render: the renderer hands it a pipeline template (D368)
	{"render/...", []string{"core/...", "gpu", "vfs", "render/..."}, nil},
	{"asset/metadata", []string{"core/...", "format/aetext"}, nil},
	{"asset", []string{"asset/metadata", "core/...", "contracts/shapes2d", "gpu", "format/...", "render/texture", "render/mesh", "render/shader", "render/material", "render/shaderx"}, nil},
	{"asset/animdata", []string{"asset", "modules/animation/anim", "core/ids"}, nil},
	{"asset/trybundle", []string{"asset", "modules/animation/anim", "core/ids"}, nil},
	{"asset/audiosidecar", []string{"asset", "modules/audio/core/edit", "format/aetext"}, nil},
	{"asset/loader", []string{"core/...", "modules/animation/anim", "gpu", "vfs", "asset", "asset/silhouette", "format/aetext", "format/fontpack", "format/matroska", "render/texture", "render/mesh", "render/shader", "render/material"}, nil},
	{"asset/pipeline", []string{"core/...", "asset", "asset/audiosidecar", "format/...", "project", "vfs", "vfs/osfs", "render/texture", "engine/res"}, nil},
	{"asset/importers/shader", []string{"core/...", "asset", "asset/pipeline", "render/shader", "render/shaderx", "render/material"}, nil},
	{"asset/importers/fontface", []string{"asset", "asset/pipeline", "format/fontpack", "render/text/shaped"}, nil},
	{"asset/importers/material", []string{"core/...", "asset", "asset/pipeline", "format/...", "render/shader", "render/material"}, nil},
	{"asset/importers/animctrl", []string{"core/...", "format/...", "asset", "asset/pipeline", "modules/animation/anim"}, nil},
	{"asset/importers/animclip", []string{"core/...", "format/...", "asset", "asset/pipeline", "modules/animation/anim", "engine/schema"}, nil},
	{"asset/importers/audio", []string{"core/...", "asset", "asset/audiosidecar", "asset/pipeline", "format/...", "modules/audio/core/..."}, nil},
	// Structured art prepares the existing texture and animation artifacts.
	{"asset/importers/artsource", []string{"modules/art/document", "modules/animation/anim", "engine/schema", "core/...", "format/...", "gpu", "asset", "asset/pipeline", "asset/importers/animclip", "asset/importers/texture"}, nil},
	{"asset/importers/...", []string{"core/...", "gpu", "asset", "asset/pipeline", "format/...", "render/texture", "render/mesh", "modules/audio/core/..."}, nil},
	{"modules/dataasset/data", []string{"core/...", "asset", "format/aetext", "engine/schema", "scene/sceneio", "scene/prefab"}, nil},
	{"modules/savegame/save", []string{"core/...", "format/aetext", "scene", "platform"}, nil},
	{"project", []string{"core/...", "format/...", "platform/input"}, nil},
	{"scene", []string{"core/...", "engine/schema", "asset", "render/..."}, nil},
	{"scene/scriptcomp", []string{"core/...", "engine/schema", "scene", "format/..."}, nil},
	{"scene/frame", []string{"core/...", "engine/schema", "asset", "gpu", "engine", "engine/recorder", "render", "render/...", "scene"}, nil},
	{"scene/sceneio", []string{"core/...", "engine/schema", "asset", "format/...", "scene", "scene/scriptcomp", "scene/prefab"}, nil},
	{"scene/propref", []string{"core/...", "engine/schema", "scene", "contracts/scriptfields", "script/abi", "script/vm"}, nil},
	{"scene/propclaim", []string{"core/...", "scene", "scene/propref"}, nil},
	{"scene/prefab", []string{"core/...", "engine/schema"}, nil},
	{"scene/prefab/author", []string{"core/...", "engine/schema", "scene/prefab"}, nil},
	{"modules/navigation/ai", []string{"core/mathx", "core/rewind", "core/rng"}, nil},
	{"modules/navigation/grid", []string{"core/...", "contracts/navigation2d"}, nil},
	{"modules/navigation/mesh", []string{"core/...", "contracts/shapes2d", "contracts/navigation2d"}, nil},
	{"contracts/dialogueui", []string{"core/ids", "format/uidoc"}, nil},
	{"contracts/cinematic", []string{"core/...", "scene"}, nil},
	{"contracts/portrait", []string{"core/..."}, nil},
	{"contracts/navigation2d", []string{"core/..."}, nil},
	{"modules/tiles/tiledeps", []string{"asset/tilechunks", "core/ids", "format/aetext"}, nil},
	{"asset/tilechunks", []string{"core/ids"}, nil},
	{"modules/tiles/internal/mapfile", nil, nil},
	{"modules/tiles", []string{"modules/tiles/internal/mapfile", "asset/tilechunks", "modules/tiles/tiledeps", "modules/navigation/ai", "modules/navigation/grid", "modules/navigation/mesh", "core/...", "asset", "contracts/...", "modules/dataasset/data", "engine", "engine/module", "engine/problems", "format/aetext", "gpu", "render/...", "modules/savegame/save", "scene", "scene/frame", "scene/sceneio", "engine/schema", "script/bind"}, nil},
	{"modules/noise", []string{"core/...", "asset", "modules/dataasset/data", "engine", "engine/module", "engine/problems", "scene", "engine/schema", "script/bind"}, nil},
	{"modules/animation/anim", []string{"core/...", "format/aetext", "engine/schema"}, nil},
	{"modules/audio/core/dsp", []string{"core/..."}, nil},
	{"modules/audio/core/mix", []string{"core/...", "modules/audio/core/dsp"}, nil},
	{"modules/audio/core/codec", []string{"core/...", "modules/audio/core/dsp", "modules/audio/core/mix"}, nil},
	{"modules/audio/core/codec/wav", []string{"core/...", "modules/audio/core/codec"}, nil},
	{"modules/audio/core/codec/vorbis", []string{"core/...", "modules/audio/core/codec", "modules/audio/core/codec/vorbis/internal/oggvorbis"}, nil},
	{"modules/audio/core/codec/vorbis/internal/oggvorbis", []string{"modules/audio/core/codec/vorbis/internal/vorbis"}, nil},
	{"modules/audio/core/codec/vorbis/internal/vorbis", nil, nil},
	// Shared bounded audio authoring kernel: no editor or device dependencies.
	{"modules/audio/core/edit", nil, nil},
	{"modules/audio/core/edit/codecsource", []string{"modules/audio/core/codec", "modules/audio/core/edit"}, nil},
	{"modules/audio/core/pump", []string{"core/...", "modules/audio/core/mix"}, nil},
	{"modules/animation/controller", []string{"core/curve", "modules/animation/anim"}, nil},
	{"modules/animation", []string{"modules/animation/controller", "core/...", "asset/animdata", "modules/animation/anim", "asset", "asset/pipeline", "asset/importers/animclip", "asset/importers/animctrl", "contracts/...", "engine", "engine/module", "engine/problems", "engine/recorder", "format/aetext", "scene", "scene/propclaim", "scene/propref", "engine/schema", "script/abi", "script/bind", "script/vm"}, nil},
	{"modules/animation/editor", with(editorAllow, "modules/animation"), nil},
	{"modules/audio/internal/quietclock", nil, nil},
	{"modules/audio", []string{"modules/audio/internal/quietclock", "core/...", "modules/audio/core/...", "asset", "asset/pipeline", "asset/importers/audio", "contracts/...", "modules/dataasset/data", "engine", "engine/module", "engine/problems", "engine/recorder", "engine/settings", "format/aetext", "platform", "platform/headless", "modules/savegame/save", "scene", "engine/schema", "script/abi", "script/bind", "script/vm"}, nil},
	{"modules/gameplay", []string{"core/...", "asset", "contracts/...", "engine", "engine/module", "engine/problems", "engine/recorder", "format/aetext", "modules/savegame/save", "scene", "scene/propclaim", "scene/propref", "engine/schema", "script/abi", "script/bind", "script/vm"}, nil},
	{"modules/gameui/authoring", []string{"core/ids", "format/uidoc"}, nil},
	{"modules/gameui/editor", with(editorAllow, "modules/gameui", "modules/gameui/authoring"), nil},
	{"modules/gameplay/editor", with(editorAllow, "modules/gameplay", "contracts/..."), nil},
	{"modules/audio/editor", with(without(editorAllow, "render", "render/..."), "render/debug", "modules/audio", "modules/audio/core/...", "contracts/..."), nil},
	{"modules/camera", []string{"core/...", "contracts/...", "engine", "engine/module", "engine/problems", "engine/settings", "render/view", "scene", "engine/schema", "script/abi", "script/bind", "script/vm"}, nil},
	{"modules/camera/editor", with(editorAllow, "modules/camera", "contracts/..."), nil},
	{"modules/render2d", []string{"core/...", "asset", "asset/silhouette", "engine", "engine/module", "engine/problems", "engine/settings", "gpu", "render/...", "scene", "scene/frame", "engine/schema", "script/bind", "contracts/camera2d", "contracts/cinematic", "contracts/shapes2d"}, nil},
	{"modules/render2d/editor", with(editorAllow, "modules/art/document", "modules/render2d", "contracts/shapes2d"), nil},
	{"modules/render3d", []string{"core/...", "asset", "asset/pipeline", "asset/importers/obj", "engine", "engine/module", "gpu", "render", "render/...", "scene", "scene/frame", "engine/schema"}, nil},
	{"modules/render3d/editor", with(editorAllow, "modules/render3d"), nil},
	{"ui", []string{"core/...", "gpu", "platform/input", "render", "render/...", "engine/schema", "scene", "asset", "format/...", "ui/..."}, nil},
	{"ui/...", []string{"core/...", "gpu", "platform/input", "render", "render/...", "engine/schema", "scene", "asset", "format/...", "ui/..."}, nil},
	{"editor/core/animedit", with(editorAllow, "modules/animation/anim"), nil},
	{"editor/core/artedit", with(editorAllow, "modules/art/document"), nil},
	{"editor/core/preview", with(editorAllow, "modules/audio/core/edit", "modules/audio/core/edit/codecsource"), nil},
	// The metadata coordinator passes a private prepared-artifact VFS to the existing runtime loader.
	{"editor/core/context", with(editorAllow, "vfs"), nil},
	{"editor/panels/animation", with(editorAllow, "modules/animation/anim"), nil},
	{"editor/core/play", with(editorAllow, "contracts/inputactions"), nil},
	{"editor/panels/gameview", with(editorAllow, "contracts/inputactions"), nil},
	{"editor/panels/animator", with(editorAllow, "modules/animation/anim"), nil},
	{"editor/...", editorAllow, nil},
	{"editor/core/code/...", with(editorAllow, "script/token"), nil},
	{"editor/panels/remoteart", with(editorAllow, "modules/art/document", "tools/artstudio/host", "tools/artstudio/remote"), nil},
	{"editor/shell/...", with(editorAllow, "modules/...", "modules/art/document", "tools/artstudio/remote"), nil},
	{"editor/panels/scripteditor", with(editorAllow, "script/debugger", "script/langsvc", "script/workspace", "script/source", "script/diag"), nil},
	{"app", []string{"..."}, nil},
	{"app/docstool", []string{"..."}, nil},
	{"app/docsview", []string{"..."}, nil},
	{"app/docsview/tryzip", nil, nil},
	{"app/docsview/story", []string{"app/docsview/tryzip", "asset", "modules/audio/core/...", "core/...", "format/...", "modules/audio", "modules/gameui", "render/text/shaped"}, nil},
	{"scene/mutate", []string{"core/...", "modules/animation/anim", "engine/schema", "asset", "format/...", "scene", "scene/sceneio", "scene/prefab", "scene/scriptcomp", "modules/dataasset/data", "render/material", "render/shader"}, nil},
	{"app/edit", []string{"..."}, nil},
	{"app/edit/...", []string{"..."}, nil},
	{"app/agentui/backend", []string{}, nil},
	{"app/projects", []string{"..."}, nil},
	{"app/projects/upgrade", []string{"app/projects", "app/assembly", "app/assembly/builtin", "app/run", "asset/pipeline", "engine/module", "format/aetext", "project", "script/bind", "core/log", "vfs/osfs"}, nil},
	{"app/supervise", []string{"..."}, nil},
	{"modules/physics", []string{"core/...", "engine", "engine/module", "engine/problems", "engine/schema", "scene", "modules/physics/world", "modules/physics/components", "modules/physics/systems", "modules/physics/stdlib", "modules/physics/settings", "contracts/..."}, nil},
	{"modules/physics/world", []string{"core/..."}, nil},
	{"modules/physics/components", []string{"core/...", "engine/schema", "scene"}, nil},
	{"modules/physics/systems", []string{"core/...", "engine", "scene", "engine/schema", "modules/physics/world", "modules/physics/components", "contracts/..."}, nil},
	{"modules/physics/stdlib", []string{"core/...", "engine", "engine/module", "scene", "engine/schema", "script/bind", "script/abi", "script/vm", "contracts/...", "modules/physics/world", "modules/physics/components", "modules/physics/systems"}, nil},
	{"modules/physics/settings", []string{"core/...", "engine/module", "format/...", "modules/physics/world"}, nil},
	{"modules/physics/editor", with(editorAllow, "modules/physics", "modules/physics/components", "modules/physics/systems", "modules/physics/world", "modules/physics/settings", "contracts/..."), nil},
	{"modules/input", []string{"core/...", "engine", "engine/module", "engine/recorder", "engine/settings", "format/...", "platform/input", "scene", "scene/frame", "engine/schema", "script/bind", "script/abi", "script/vm", "contracts/inputactions", "contracts/localplay", "modules/savegame/save"}, nil},
	{"contracts/inputactions", []string{"core/...", "platform/input"}, nil},
	{"contracts/localplay", []string{"core/..."}, nil},
	{"modules/narrative", []string{"format/matroska", "core/...", "scene/frame", "modules/animation/anim", "asset/animdata", "asset", "contracts/...", "engine", "engine/module", "engine/problems", "engine/settings", "engine/schema", "format/uidoc", "format/dialogue", "format/sequence", "format/aetext", "scene", "modules/savegame/save", "script/abi", "script/bind", "script/vm"}, nil},
	{"modules/gameui/internal/nineslice", []string{"core/mathx", "format/uidoc", "render/texture"}, nil},
	{"modules/gameui", []string{"modules/gameui/internal/nineslice", "format/fontpack", "format/locales", "engine/i18n", "format/aetext", "engine/settings", "core/...", "asset", "contracts/...", "engine", "engine/module", "engine/problems", "engine/res", "gpu", "format/uidoc", "platform", "platform/input", "render", "render/...", "scene", "scene/frame", "engine/schema", "script/abi", "script/bind", "script/vm", "ui/draw"}, nil},
	{"modules/input/editor", with(editorAllow, "modules/input"), nil},
	{"modules/debug", []string{"core/...", "engine", "engine/module", "scene", "scene/frame", "engine/schema", "render", "render/...", "script/bind", "script/vm", "contracts/..."}, nil},
	{"modules/debug/editor", with(editorAllow, "modules/debug", "contracts/..."), nil},
	{"contracts/scriptevents", []string{"core/...", "scene", "script/abi", "script/vm"}, nil},
	{"contracts/scriptfields", []string{"core/...", "scene", "script/abi", "script/vm"}, nil},
	{"contracts/scriptcall", []string{"core/...", "scene", "script/vm"}, nil},
	{"contracts/scriptwait", []string{"core/..."}, nil},
	{"contracts/signals", []string{"core/...", "scene", "script/vm"}, nil},
	{"contracts/scriptpool", []string{"core/...", "scene"}, nil},
	{"contracts/persistence", []string{"core/...", "engine", "format/aetext", "modules/savegame/save", "scene", "script/abi", "script/vm"}, nil},
	{"contracts/physics2d", []string{"core/...", "scene"}, nil},
	{"contracts/debugdraw", []string{"core/...", "scene"}, nil},
	{"contracts/camera2d", []string{"core/...", "scene", "render/view"}, nil},
	{"contracts/shapes2d", []string{"core/..."}, nil},
	{"engine/problems", []string{"core/...", "scene"}, nil},
	{"engine/i18n", []string{"core/...", "format/aetext", "format/locales"}, nil},
	{"engine/settings", []string{"core/...", "engine/i18n", "engine/problems", "format/...", "engine/schema"}, nil},
	{"engine/settings/settingsui", []string{"core/...", "engine/i18n", "engine/settings", "platform/input", "engine/schema", "ui/..."}, nil},
	{"engine/module", []string{"core/...", "engine", "engine/res", "engine/problems", "engine/settings", "format/...", "engine/schema", "scene", "asset", "script/abi", "script/bind", "contracts/scriptevents", "contracts/signals", "contracts/persistence", "vfs"}, nil},
	{"engine/base", []string{"core/...", "engine", "engine/module", "engine/schema", "scene", "scene/...", "engine/problems"}, nil},
	// Docs validate prepared Try payloads and parse source packages at build time; importer/pipeline and the compiler remain outside this layer.
	{"engine/docs", []string{"asset/trybundle", "engine/settings", "engine/docs/democheck", "format/...", "core/...", "engine/schema", "engine/module", "engine/res", "asset", "script/abi", "script/bind", "script/bind/manifest", "script/diag", "script/parser", "script/source", "script/types"}, nil},
	{"engine/docs/democheck", nil, nil},
	{"sdk", []string{"core/...", "engine", "engine/module", "engine/problems", "engine/settings", "engine/schema", "scene", "asset", "asset/...", "render", "render/host", "render/postfx", "render/shader", "modules/...", "platform/input", "script/bind", "contracts/...", "script/vm", "modules/dataasset/data"}, nil},
	{"app/crash", []string{"core/...", "engine", "engine/recorder", "format/..."}, nil},
	{"app/run", []string{"..."}, nil},
	{"app/playground", []string{"core/...", "asset", "asset/loader", "contracts/persistence", "engine", "engine/base", "engine/module", "engine/recorder", "engine/problems",
		"engine/docs", "format/...", "app/assembly", "app/assembly/playground", "modules/scripting/systems", "modules/render2d",
		"platform", "platform/input", "render", "render/...", "scene", "scene/...", "engine/schema", "script/...", "vfs"}, nil},
	{"demos/...", []string{"..."}, nil},
	{"cmd/...", []string{"..."}, nil},
	{"tests/...", []string{"..."}, nil},
	{"tools/...", []string{"..."}, nil},
	{"examples/...", []string{"sdk"}, nil},
	{"script/abi", []string{"core/...", "engine/schema"}, nil},
	{"script/source", scriptDev, nil},
	{"script/token", scriptDev, nil},
	{"script/diag", append(slices.Clone(scriptDev), "engine/i18n"), nil},
	{"script/lexer", scriptDev, nil},
	{"script/ast", scriptDev, nil},
	{"script/parser", scriptDev, nil},
	{"script/types", scriptDev, nil},
	{"script/resolver", scriptDev, nil},
	{"script/checker", scriptDev, nil},
	{"script/asm", scriptDev, nil},
	{"script/compiler", scriptDev, nil},
	{"script/debugger", []string{"script/bytecode", "script/vm"}, nil},
	{"script/harness", with(scriptDev, "script/bind", "script/verify", "script/vm", "script/workspace"), nil},
	{"script/bytecode", scriptRuntime, nil},
	{"script/verify", scriptRuntime, nil},
	{"script/vm", scriptRuntime, nil},
	{"script/bind", with(scriptRuntime, "scene", "engine", "asset", "platform/input"), nil},
	{"script/stdlib", with(scriptRuntime, "script/bind", "scene", "scene/...", "engine", "asset", "platform/input"), nil},
	{"script/coroutine", scriptRuntime, nil},
	{"script/signal", scriptRuntime, nil},
	{"script/runtime", with(scriptRuntime, "script/bind", "script/coroutine", "script/signal", "scene", "scene/...", "engine", "engine/recorder", "asset", "asset/...", "platform/input", "contracts/scriptevents", "contracts/scriptfields", "contracts/scriptcall", "contracts/signals", "contracts/persistence"), nil},
	{"script/reload", with(scriptRuntime, "script/runtime"), nil},
	{"modules/scripting/stdlib", with(scriptRuntime, "script/bind", "script/stdlib", "scene", "scene/...", "engine", "asset", "platform/input", "contracts/physics2d"), nil},
	{"modules/scripting/systems", with(scriptRuntime, "script/bind", "script/runtime", "script/stdlib", "modules/scripting/stdlib", "engine", "scene", "contracts/scriptevents", "contracts/scriptfields", "contracts/scriptcall", "contracts/scriptwait", "contracts/signals", "script/signal", "contracts/scriptpool", "contracts/persistence"), nil},
	{"modules/scripting", with(scriptRuntime, "engine", "engine/module", "scene", "scene/scriptcomp", "script/bind", "modules/scripting/systems", "modules/scripting/stdlib", "script/stdlib", "asset/pipeline", "asset/importers/script", "script/workspace", "contracts/scriptevents", "contracts/scriptfields", "contracts/scriptcall", "contracts/scriptwait", "contracts/signals", "contracts/scriptpool", "contracts/persistence"), nil},
	{"asset/importers/script", with(scriptDev, "asset", "asset/pipeline", "script/workspace"), nil},
	{"script/bind/manifest", with(scriptRuntime, "script/bind", "script/runtime", "format/..."), nil},
	{"script/workspace", with(scriptDev, "script/bind/manifest"), nil},
	{"script/langsvc", with(scriptDev, "script/workspace", "script/bind/manifest"), nil},
}

var osFileFuncs = map[string]bool{
	"Open": true, "OpenFile": true, "Create": true, "CreateTemp": true,
	"ReadFile": true, "WriteFile": true, "ReadDir": true, "MkdirAll": true,
	"Mkdir": true, "Remove": true, "RemoveAll": true, "Rename": true, "Stat": true,
}

var fsAllowed = []string{
	"vfs/...",
	"platform/...",
	"tools/...",
	"cmd/...",
	"project",
	"project/...",
	"app/agent/...",
	"app/agentui/...", // the Claude backend writes its MCP config and runs the CLI (D341)
	"tests/fixture",
	"modules/savegame/save", // slot files next to the player profile (D262)
	"asset/pipeline",
	"asset/importers/shader", // glslangValidator checks every variant from temporary files (D367)
	"app/bootstrap",
	"app",
	"app/docstool",
	"app/run",
	"app/crash",
	"app/edit",
	"app/edit/agentbridge", // agent script edits of closed scripts and their Undo (11b5a)
	"update",               // downloads and installs new versions over the installed files (11i4)
	"app/projects",
	"app/projects/upgrade",
	"app/supervise",
	"runtime/player",
	"app/export",
	"app/export/...",
	"editor/core/assetops",
	"editor/core/prefabs",
	"editor/core/dataedit",
	"editor/core/animedit",
	"editor/core/slice",
	"editor/core/agentui", // session logs of the Agent panel in .aego/user/agent (D343)
	"editor/core/prefs",   // prefs.aetext with the editor theme in the config directory (D345)
	"editor/core/preview",
	"editor/core/vcs",
	"editor/core/capture",
	"editor/core/refs",
	"editor/panels/assets",
	"editor/core/document",
	"editor/shell/launcher",
	"editor/panels/scripteditor",
	"editor/core/session",
	"editor/core/state",
	"editor/panels/welcome",
	"editor/panels/remoteart", // locates built .cache/artstudio/artstudio.wasm for LAN serving
	"script/workspace",
	"demos/asset-hot-reload",
}

var denied = []struct {
	pkg  string
	deny []string
}{
	{"engine/module", []string{"editor/...", "asset/pipeline", "asset/importers/...", "app/..."}},
	{"scene/...", []string{"engine/module"}},
	{"engine/schema", []string{"engine/module"}},
	{"engine/module", []string{"app/...", "engine/base"}},
	// Script registration uses only the existing bind adapter; the allowlist still rejects compiler/workspace/runtime and all other script packages.
	{"modules/render2d", []string{"modules/render3d", "modules/render3d/...", "editor/...", "modules/render2d/editor"}},
	{"modules/render3d", []string{"modules/render2d", "modules/render2d/...", "script/...", "editor/...", "modules/render3d/editor"}},
	{"modules/scripting", []string{"modules/render2d", "modules/render2d/...", "modules/render3d", "modules/render3d/...", "editor/...", "modules/physics", "modules/physics/..."}},
	{"sdk", []string{"app/...", "engine/base"}},
	{"editor/...", []string{"app/...", "engine/base", "modules/scripting"}},
	{"app/run", []string{"editor/..."}},
	{"app/projects", []string{"editor/..."}},
	{"app/projects/upgrade", []string{"editor/..."}},
	{"engine/base", []string{"modules/render3d", "modules/render3d/...", "asset/pipeline", "asset/importers/...", "editor/..."}},
	{"app/playground", []string{"platform/sdl", "gpu/gl33", "gpu/gl33/...", "asset/pipeline", "asset/importers/...", "modules/render3d", "modules/render3d/...", "editor/..."}},
	{"app/docsview", []string{"platform/sdl", "gpu/gl33", "gpu/gl33/...", "editor/shell", "editor/shell/...", "asset/importers/...", "script/compiler", "script/workspace"}},
	{"scene/mutate", []string{"editor/...", "ui/...", "platform/...", "engine", "app/..."}},
	{"app/agent", []string{"editor/...", "ui/...", "platform/sdl"}},
	{"runtime/...", []string{"editor/..."}},
	{"runtime/...", []string{"asset/pipeline", "asset/importers/...", "project", "app/run", "app/edit", "app/export", "app/export/..."}},
	{"sdk", []string{"editor/..."}},
	{"modules/physics/world", []string{"scene", "scene/...", "engine/schema", "render", "render/...", "engine", "engine/...", "script/...", "contracts/..."}},
	{"modules/physics/...", []string{"modules/render2d", "modules/render2d/...", "modules/render3d", "modules/render3d/...", "app/...", "asset/pipeline", "asset/importers/..."}},
	{"modules/physics/components", []string{"script/...", "engine"}},
	{"modules/physics/systems", []string{"script/...", "editor/..."}},
	{"modules/physics", []string{"modules/physics/editor", "project"}},
	{"modules/physics/systems", []string{"modules/physics/editor", "project"}},
	{"modules/physics/settings", []string{"project", "editor/...", "script/..."}},
	{"modules/physics/stdlib", []string{"script/runtime", "script/compiler", "script/checker", "editor/...", "render", "render/..."}},
	{"modules/input", []string{"editor/...", "modules/input/editor", "project", "app/..."}},
	{"contracts/...", []string{"modules/physics/...", "engine", "engine/...", "editor/...", "render", "render/..."}},
	{"script/bytecode", scriptCompilerOnly},
	{"script/verify", scriptCompilerOnly},
	{"script/vm", scriptCompilerOnly},
	{"script/bind", scriptCompilerOnly},
	{"script/coroutine", scriptCompilerOnly},
	{"script/signal", scriptCompilerOnly},
	{"script/stdlib", scriptCompilerOnly},
	{"script/runtime", scriptCompilerOnly},
	{"modules/scripting/systems", scriptCompilerOnly},
	{"script/reload", scriptCompilerOnly},
}

var cgoAllowed = []string{"platform/sdl", "gpu/gl33/gl"}

var serviceTypes = map[string]bool{
	"*engine.Engine": true, "engine.Engine": true, "*engine.Builder": true,
	"gpu.Device": true, "platform.Platform": true, "platform.Window": true,
	"*log.Logger": true, "vfs.FS": true, "*vfs.VFS": true, "*input.State": true,
}

var servicePkgs = map[string]bool{
	"engine": true, "gpu": true, "gl33": true, "null": true, "platform": true,
	"sdl": true, "headless": true, "log": true, "vfs": true,
}

func ruleFor(p string) (rule, bool) {
	best, bestScore := rule{}, -1
	for _, r := range rules {
		if !match(r.pkg, p) {
			continue
		}
		score := len(strings.TrimSuffix(r.pkg, "/...")) * 2
		if !strings.HasSuffix(r.pkg, "/...") {
			score++
		}
		if score > bestScore {
			best, bestScore = r, score
		}
	}
	return best, bestScore >= 0
}

func checkSources(root string) ([]string, error) {
	var out []string
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (path == filepath.Join(root, "examples", "platformer") || strings.HasPrefix(name, ".") || name == "third_party" || name == "testdata" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		dir := filepath.ToSlash(filepath.Dir(rel))
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution|parser.ParseComments)
		if err != nil {
			return err
		}
		out = append(out, inspectFile(fset, f, rel, dir)...)
		return nil
	})
	return out, err
}

func inspectFile(fset *token.FileSet, f *ast.File, file, dir string) []string {
	var out []string
	osName := ""
	for _, imp := range f.Imports {
		p := strings.Trim(imp.Path.Value, `"`)
		if p == "C" && !allowed(cgoAllowed, dir) {
			out = append(out, fmt.Sprintf("%s: cgo is only allowed in %v", file, cgoAllowed))
		}
		if p == "syscall/js" && !jsOnly(f, file) {
			out = append(out, fmt.Sprintf("%s: syscall/js in a file that also builds outside js", file))
		}
		if p == "os" {
			osName = "os"
			if imp.Name != nil {
				osName = imp.Name.Name
			}
		}
	}
	if osName != "" && !allowed(fsAllowed, dir) {
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if ok && id.Name == osName && osFileFuncs[sel.Sel.Name] {
				out = append(out, fmt.Sprintf("%s: os.%s outside vfs/platform", fset.Position(sel.Pos()), sel.Sel.Name))
			}
			return true
		})
	}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if vs.Type != nil && serviceTypes[types.ExprString(vs.Type)] {
				out = append(out, fmt.Sprintf("%s: global service variable %s", fset.Position(vs.Pos()), types.ExprString(vs.Type)))
				continue
			}
			for _, v := range vs.Values {
				if isServiceValue(v) {
					out = append(out, fmt.Sprintf("%s: global service variable", fset.Position(vs.Pos())))
					break
				}
			}
		}
	}
	return out
}

func isServiceValue(e ast.Expr) bool {
	if u, ok := e.(*ast.UnaryExpr); ok {
		e = u.X
	}
	switch x := e.(type) {
	case *ast.CallExpr:
		sel, ok := x.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		return ok && servicePkgs[id.Name] && strings.HasPrefix(sel.Sel.Name, "New")
	case *ast.CompositeLit:
		if x.Type == nil {
			return false
		}
		t := types.ExprString(x.Type)
		return serviceTypes[t] || serviceTypes["*"+t]
	}
	return false
}

// layerRule returns the layer rule an import from -> to breaks, or "".
func layerRule(from, to string) string {
	r, ok := ruleFor(from)
	if ok && !allowed(r.allow, to) {
		return "layer:" + r.pkg
	}
	for _, d := range denied {
		if match(d.pkg, from) && allowed(d.deny, to) {
			return "denied:" + d.pkg
		}
	}
	return ""
}

func jsOnly(f *ast.File, file string) bool {
	base := strings.TrimSuffix(path.Base(file), ".go")
	if strings.HasSuffix(base, "_js") || strings.HasSuffix(base, "_js_wasm") {
		return true
	}
	for _, cg := range f.Comments {
		if cg.Pos() > f.Package {
			break
		}
		for _, c := range cg.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			x, err := constraint.Parse(c.Text)
			if err != nil {
				return false
			}
			others := func(v bool) func(string) bool {
				return func(tag string) bool { return tag != "js" && tag != "wasm" && v }
			}
			return !x.Eval(others(true)) && !x.Eval(others(false))
		}
	}
	return false
}

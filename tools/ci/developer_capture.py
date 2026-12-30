"""Capture local developer tool fixtures against a frozen plan."""

from datetime import datetime, timezone
from itertools import product
import argparse
import json
import os
from pathlib import Path
import platform
import re
import shlex
import subprocess
import tempfile
import time
import sys

import developer_acceptance as acceptance
import developer_baseline as baseline
from developer_evidence import guide_observed, passed, record, run_tests, save_batch, unused_path, write
import developer_try
import developer_feedback

ROOT = acceptance.ROOT


def vm_fixtures():
    cases = (
        ("B01", "TestBoundarySource", "first second unicode", "two ranges match CRLF, tab, Cyrillic, combining mark and emoji"),
        ("B02", "TestBoundarySource", "blank comment closing", "all three unbound, no relocation to Other"),
        ("B03", "TestBoundarySource", "outer inner after", "x absent before declaration, then 1, 42, 2 in Watch and locals"),
        ("B04", "TestBoundarySteps", "into over out", "Body, B, C, B, Body with unchanged caller and values 3, 3, 5, 6"),
        ("B05", "TestBoundaryRepeat", "loop recursion", "three loop visits, six distinct calls, score 10210 before last operation"),
        ("B06", "TestSignalOrder", "origin first second finish", "order 0, 1, 12, 123, 1234, two handlers and one emission"),
        ("B07", "TestBoundaryHost", "plain nested", "Mark, Nested, Child, Mark, exact script frame count and caller"),
        ("B08", "TestBoundaryBudget", "paused repeated exhausted", "180 instructions, one budget fault, no cost during waits"),
        ("B09", "TestBoundaryFault", "before after", "fault at division, exact side effect count, no second stop"),
        ("B10", "TestBoundaryProfiles", "debug development release legacy", "profile capabilities, AESB round trip and no private source in player"),
    )
    for mode in ("headless", "nonative", "wasm"):
        for path in ("plain", "callback"):
            for end in ("return", "abort"):
                for case, name, actions, observation in cases:
                    package = "script/runtime" if case == "B06" else "script/debugger"
                    for action in actions.split():
                        group = f"{name}/{action}" if case in ("B09", "B10") else name
                        suffix = f"{path}/{end}"
                        test = f"{group}/{suffix}"
                        if case == "B10":
                            result = "host rejection, no score" if end == "abort" else "score 6"
                        else:
                            result = "cancelled without resuming" if end == "abort" else "returned once"
                        yield ("S16-" + case, f"{mode}/{suffix}/{action}", mode, package, test,
                               f"{observation}, {result}")


def local_target():
    system = {"Darwin": "macos", "Linux": "linux", "Windows": "windows"}.get(platform.system())
    arch = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64", "aarch64": "arm64"}.get(platform.machine().lower())
    goos = os.environ.get("GOOS") or platform.system().lower()
    if goos != platform.system().lower() or os.environ.get("GOARCH") not in ("", None, arch):
        return None
    key = f"{system}-{arch}"
    return key if key in acceptance.DESKTOP else None


GUIDES = {
    "debug": "editor#stop-on-a-script-statement",
    "profile": "editor#find-an-expensive-script-call",
    "replay": "editor#debug-a-recorded-game",
    "test": "editor#test-a-script-before-saving",
    "diagnostics": "editor#crash-reports",
    "settings": "settings",
    "references": "editor#find-references",
    "export": "cli#aego-export",
    "chapter": "cli#aego-content",
    "upgrade": "cli#aego-project-upgrade",
    "extension": "extensions",
}


def guide_cases():
    for action, ref in GUIDES.items():
        for lang, theme, scale, control in product(*acceptance.dimensions("L04", action)):
            profile = f"{lang}-{theme}-{scale.removesuffix('pct')}"
            test = f"TestDeveloperGuidesNative/{profile}"
            yield ("S16-L04", f"{lang}/{theme}/{scale}/{control}/{action}", "native",
                   "app/edit", test, f"guide {profile} {control} {ref} opened")


def export_cases():
    browser = {
        "S16-J01": ("TestWebCompatibility", "compatibility"),
        "S16-J02": ("TestWebUpdate", "chapter"),
        "S16-J03": ("TestWebEpisode", "archives"),
        "S16-J04": ("TestWebDelivery", "delivery"),
        "S16-J05": ("TestWebDelivery", "delivery"),
        "S16-J06": ("TestWebUpdate", "queue"),
        "S16-J07": ("TestWebUpdate", "update"),
        "S16-J08": ("TestWebRestart", "restart"),
        "S16-J09": ("TestWebRejectedUpdate", "rejection"),
        "S16-J10": ("TestWebEpisode", "chapter"),
    }
    for row in acceptance.cases():
        if row["id"] not in browser:
            continue
        test, label = browser[row["id"]]
        for action in row["variants"].split():
            for target, layout, cache, transfer in product(*acceptance.dimensions(row["id"][4:], action)):
                if target in acceptance.WEB:
                    path = f"{target}/{layout}/{cache}/{transfer}/{action}"
                    suite = test + target[3:] if test == "TestWebRestart" else test
                    yield (row["id"], path, "browser", "app/export", suite, f"{label} {path} checked")
    for game, target, mode in product(acceptance.GAMES, acceptance.DESKTOP, ("server", "mobile")):
        path = f"{game}/{target}/{mode}"
        yield ("S16-I01", f"{path}/{mode}", "nonative", "app/export",
               "TestCheckProfileMatrix/" + path, f"profile {path} checked")
    for web in acceptance.WEB:
        yield from build_cases(web)
    target = local_target()
    if not target:
        return
    yield from build_cases(target)
    for kind, cache, transfer in product(("loose", "single", "multiple"), ("cold", "warm"), ("full", "range")):
        path = f"{kind}/{cache}/{transfer}"
        yield ("S16-J01", f"{target}/{path}/{kind}", "export", "app/export",
               f"TestExportCompatibility/{kind}", f"compatibility {path} checked")
    delivery = {
        "S16-J02": ("TestEpisodeChapter", "chapter"),
        "S16-J04": ("TestEpisodeHTTP", "delivery"),
        "S16-J05": ("TestEpisodeHTTP", "delivery"),
        "S16-J06": ("TestEpisodeQueue", "queue"),
        "S16-J07": ("TestEpisodeUpdate", "update"),
        "S16-J08": ("TestEpisodeRestart", "restart"),
        "S16-J09": ("TestEpisodeReject", "rejection"),
        "S16-J10": ("TestEpisodeChapter", "chapter"),
    }
    for row in acceptance.cases():
        if row["id"] not in delivery:
            continue
        for action in row["variants"].split():
            targets, layouts, caches, transfers = acceptance.dimensions(row["id"][4:], action)
            if target in targets:
                for layout, cache, transfer in product(layouts, caches, transfers):
                    path = f"{layout}/{cache}/{transfer}/{action}"
                    name, marker = delivery[row["id"]]
                    yield (row["id"], f"{target}/{path}", "export", "app/export",
                           name, f"{marker} {path} checked")

def build_cases(target):
    web = target in acceptance.WEB
    runner = "browser" if web else "export"
    tests = {
        "profile": ("TestStandaloneProfiles", "TestBrowserProfiles"),
        "legacy": ("TestLegacyExportCLI", "TestBrowserLegacyCLI"),
        "application": ("TestStandaloneApplication", "TestBrowserApplication"),
        "trim": ("TestStandaloneTrim", "TestBrowserTrim"),
        "publication": ("TestPublicationMatrix", "TestBrowserPublication"),
    }
    for game, mode in product(acceptance.GAMES, ("debug", "development", "release")):
        path = f"{game}/{mode}"
        variant = f"{game}/{target}/{mode}"

        def entry(case, action, suite, marker, profile=mode):
            name = tests[suite][int(web)] + "/" + path
            key = f"{game}/{target}/{profile}/{action}"
            required = [marker + " checked"]
            if web:
                if suite == "legacy":
                    required = [f"legacy {variant}/{action} checked"]
                elif suite == "trim":
                    required.extend(f"{layout} {variant} checked" for layout in ("full", "reduced"))
                else:
                    required.append(f"{suite} {variant} checked")
            return "S16-" + case, key, runner, "app/export", name, " && ".join(required)

        yield entry("I01", mode, "profile", "profile " + path)
        if web and mode == "development":
            for preset in ("server", "mobile"):
                yield entry("I01", preset, "profile", f"preflight {game}/web/{preset}", preset)
        if mode == "release":
            for action in ("inventory", "imports", "endpoints"):
                yield entry("I06", action, "profile", f"release {game}/{action}")
        if mode == "debug":
            continue
        for code, suite, label, actions in (
            ("I02", "legacy", "legacy", "development release"),
            ("I03", "application", "application", "identity icon language quality compression scene"),
            ("I04", "publication", "publication", "dirty imported racing"),
            ("I05", "trim", "trim", "full reduced found missing"),
            ("I07", "publication", "publication", "target budget metadata scene font"),
            ("I08", "profile", "report", "original rename replace"),
            ("I09", "publication", "identity", "first relocated importer"),
            ("I10", "publication", "publication", "preflight import compile pack publish occupied foreign retry"),
        ):
            for action in actions.split():
                yield entry(code, action, suite, f"{label} {path}/{action}")


def launch_cases():
    host = local_target()
    for game, target, phase in product(*acceptance.dimensions("L06", "launch")):
        if target != host and not (host == "linux-amd64" and target in acceptance.WEB):
            continue
        web = target in acceptance.WEB
        suite = "TestBrowserLaunchCache" if web else "TestDesktopLaunchCache"
        markers = [f"launch {game}/{target}/{mode}/{phase} checked" for mode in ("development", "release")]
        yield ("S16-L06", f"{game}/{target}/{phase}/launch", "browser" if web else "window",
               "app/export", f"{suite}/{game}", " && ".join(markers))


def upgrade_cases():
    target = local_target()
    if not target:
        return
    for row in acceptance.cases():
        code = row["id"][4:]
        if not code.startswith("K"):
            continue
        for action in row["variants"].split():
            test = "TestArchivedProjects"
            if code == "K02":
                test = "TestArchivedPreview"
            elif code == "K07":
                test = "TestArchivedRecovery"
            elif code == "K08" and action != "unicode":
                test = "TestArchivedPaths"
            elif action == "old-editor":
                test = "TestPreviousEditor"
            _, *axes = acceptance.dimensions(code, action)
            for variant in product(*axes):
                path = "/".join((*variant, action))
                yield (row["id"], f"{target}/{path}", "export", "app/projects/upgrade",
                       test, f"upgrade {path} checked")


def airlock_cases():
    for mode, branch in product(*acceptance.dimensions("L01", "defect")):
        for action in ("defect", "report", "reproduce", "stop", "patch", "red", "green"):
            yield ("S16-L01", f"{mode}/{branch}/{action}", mode, "tests/storyreplay",
                   f"TestAirlockIncident/{branch}", f"airlock {branch}/{action} checked")
        for action in ("v1", "v2", "torn"):
            variant = f"{mode}/{branch}/{action}"
            if mode == "wasm":
                observed = " && ".join(acceptance.delivery_matrix({"case": "S16-L01", "variant": variant}).values())
                yield ("S16-L01", variant, "browser", "app/export", "TestWebAirlockDelivery", observed)
            else:
                observed = " && ".join(f"delivery {target}/{branch}/{action} checked" for target in ("linux/amd64", "web"))
                yield ("S16-L01", variant, mode, "app/export", "TestNightWatchDelivery", observed)


def fixtures(*, native_gl=False):
    yield from airlock_cases()
    for profile in ("debug", "release"):
        for path in ("direct", "nested"):
            prefix = f"{profile}/{path}"
            for layout in ("minimal", "standard", "extension"):
                variant = f"{prefix}/{layout}"
                yield ("S16-A04", variant, "nonative", "tests/modulecheck",
                       "TestAssemblyScript/" + variant, f"assembly {variant} checked")
            debug = profile == "debug"
            suite = "TestBoundaryHost" if debug else "TestReleaseBoundaryHost"
            entry = "plain" if path == "direct" else "callback"
            for action, end, observed in (
                ("nested", "return", "Child entered through Nested" if debug else "Child returned to Body"),
                ("suspend", "abort", "waiting in Child after Mark 1" if debug else "no symbols, unbound breakpoint"),
                ("resume", "return", "score=123 returns=1"),
                ("abort", "abort", "score=12 returns=0" if debug else "score=1 returns=1"),
            ):
                yield ("S16-A05", f"{prefix}/{action}", "headless", "script/debugger",
                       f"{suite}/{entry}/{end}", f"callback {prefix}/{action} {observed}")
            for action in ("source", "restore", "corrupt"):
                variant = f"{prefix}/{action}"
                yield ("S16-A06", variant, "headless", "script/runtime",
                       f"TestPortableRuntime/{prefix}", f"snapshot {variant} checked")
            for layout, order in (("shared", "release-first"), ("separate", "release-second")):
                for action in (layout, order):
                    variant = f"{prefix}/{action}"
                    yield ("S16-A07", variant, "headless", "vfs/pakfs",
                           f"TestPackageGeneration/{prefix}/{layout}", f"archives {variant} checked")
    for generation, program in product(("baseline", "candidate"), ("minimal", "stock")):
        variant = f"{generation}/wasm/release/{program}"
        yield ("S16-A08", variant, "browser", "app/export",
               f"TestReleaseWasmBudget/{generation}", f"release {variant} checked")
    for generation in ("baseline", "candidate"):
        yield ("S16-L08", f"{generation}/sizes", "browser", "app/export",
               f"TestReleaseWasmBudget/{generation}", f"{generation}/sizes checked")
    for generation, change in product(("baseline", "candidate"), ("source", "importer", "config")):
        variant = f"{generation}/{change}"
        yield ("S16-A09", variant, "nonative", "app/export",
               "TestBuildInputsAfterReimport", f"inputs {variant} checked")
    for subject, package, test in (
        ("snapshot", "engine", "TestWorldSnapshotFormats"),
        ("tape", "editor/core/play", "TestPlayTapeFormats"),
        ("report", "project/diagnostics", "TestReportFormats"),
        ("settings", "project", "TestSettingsFormats"),
        ("manifest", "runtime/bundle", "TestManifestFormats"),
        ("package", "vfs/pakfs", "TestPackageFormats"),
        ("migration", "app/projects/upgrade", "TestMigrationFormats"),
    ):
        for kind in ("legacy", "current", "unknown", "damaged"):
            variant = f"{subject}/{kind}"
            run = "TestBackupBeforeTypeAnnotations" if variant == "migration/legacy" else test
            yield ("S16-A10", variant, "nonative", package, run, f"format {variant} checked")
    for fps, language in product((30, 60, 144), acceptance.LANG):
        portal = "TestPlatformerPlayTapeRU" if language == "ru" else "TestPlatformerPlayTape"
        for game, mode, package, test in (
            ("platformer-stable", "nonative", "app/edit", f"{portal}/{fps}/fresh-process"),
            ("ui-coop", "nonative", "tests/integration", f"TestGameUIScreenCommandReplay/{language}/record=false/{fps}"),
            ("topdown", "nonative", "app/export", "TestTopdownPackages/current/builtin/disk"),
            ("new", "export", "app/edit", f"TestLauncherDelivery/new/{language}"),
            ("template", "export", "app/edit", f"TestLauncherDelivery/template/{language}"),
        ):
            variant = f"{fps}fps/{language}/{game}"
            yield ("S16-L02", variant, mode, package, test, f"game {variant} checked")
    yield from vm_fixtures()
    yield from export_cases()
    yield from launch_cases()
    if local_target() == "linux-amd64":
        for phase in ("baseline", "candidate"):
            yield ("S16-L08", f"{phase}/pairs", "export", "app/export",
                   "TestPairedPerformance", f"{phase}/pairs checked")
            yield ("S16-L08", f"{phase}/lifecycle-100", "export", "app/export",
                   f"TestEditorLifetimes/{phase}", f"{phase}/lifecycle-100 checked")
            checks = " && ".join(f"{phase}/studio {browser} checked" for browser in ("chromium", "firefox"))
            yield ("S16-L08", f"{phase}/studio", "studio", "tools/artstudio/release",
                   f"TestStudioBrowser/{phase}", checks)
    target = local_target()
    if target in acceptance.DESKTOP:
        system = target.split("-")[0]
        suite = {"linux": "TestLinuxPackages", "macos": "TestMacPackages", "windows": "TestWindowsPackages"}[system]
        cases = next(row for row in acceptance.cases() if row["id"] == "S16-L07")
        for action in cases["variants"].split():
            for package, profile in product(*acceptance.dimensions("L07", action)):
                if package.startswith(target + "/"):
                    variant = f"{package}/{profile}/{action}"
                    yield ("S16-L07", variant, "window", "tests/update", suite, f"install {variant} checked")
    yield from upgrade_cases()
    for client, test in (
        ("editor", "TestAgentDefaultsRevisionAndHistory"),
        ("cli", "TestProjectSettingsClients/cli"),
        ("mcp", "TestProjectSettingsClients/mcp"),
        ("sdk", "TestExternalSettingsClient"),
    ):
        for action in ("read", "write", "cancel", "stale"):
            variant = f"{client}/{action}"
            yield ("S16-L03", variant, "nonative", "tests/integration", test,
                   f"settings client {variant} checked")
    for fps in (30, 60, 144):
        for process in ("same-process", "fresh-process"):
            for mark in ("start", "early", "pre-event", "post-event", "late"):
                yield ("S16-E01", f"{fps}fps/{process}/{mark}", "nonative", "tests/integration",
                       f"TestPortablePulse/{fps}/{process}", f"Pulse restored at {mark}, all frames and Peaked count matched")
            for target, detail in (
                ("cli", "CLI owner digest for the paused world matched Code"),
                ("editor", "Code reported frame, tick, scene entry, current hash and codec versions"),
                ("wrong-owner", "replacing an unhashable service ID changed both digests and reported the uncovered service"),
            ):
                yield ("S16-E02", f"{fps}fps/{process}/{target}", "nonative", "app/edit",
                       f"TestCodeFixedTrace/{fps}/{process}", detail)
            for action, detail in (
                ("aliases", "aliases shared both writes, 7 then 12"),
                ("timer", "timer resumed the waiter once"),
                ("contact", "contact stayed active without a second entry"),
                ("marker", "marker fired once after the coroutine"),
                ("coroutine", "coroutine resumed from the restored VM after two frames"),
            ):
                yield ("S16-E03", f"{fps}fps/{process}/{action}", "nonative", "tests/integration",
                       f"TestImpactReplay/{fps}/{process}", detail)
            for feature, steps in (("E04", ("enter", "leave", "reenter", "reopened")),
                                   ("E08", ("scrub", "branch", "original"))):
                for step in steps:
                    yield ("S16-" + feature, f"{fps}fps/{process}/{step}", "nonative", "app/edit",
                           f"TestPlatformerPlayTape/{fps}/{process}", f"{step} checked against portal history, position, camera and one active loop")
            for phase in ("zero-step", "multi-step"):
                yield ("S16-E05", f"{fps}fps/{process}/{phase}", "nonative", "tests/integration",
                       f"TestPlatformerProjection/{fps}/{process}", f"{phase} frames exercised, two button receipts and player state matched for 180 fixed ticks")
            for phase in ("host", "callback"):
                yield ("S16-E06", f"{fps}fps/{process}/{phase}", "nonative", "app/edit",
                       f"TestCodeReplayBoundary/{fps}/{process}", f"{phase} reported previous frame, refused partial save and resumed once")
            for fault in ("missing-codec", "package", "corrupt"):
                yield ("S16-E07", f"{fps}fps/{process}/{fault}", "nonative", "tests/integration",
                       f"TestPortablePulse/{fps}/{process}", f"Pulse rejected {fault}, original world unchanged and able to advance")
            for tick, detail in (
                (137, "first RNG difference identified and editor navigated to containing frame"),
                (138, "RNG restored on the next tick, final state hashes agree"),
            ):
                yield ("S16-E09", f"{fps}fps/{process}/tick-{tick}", "nonative", "app/edit",
                       f"TestCodeFixedTrace/{fps}/{process}", detail)
            for action, detail in (
                ("reward", "balance returned from 7 to 22 exactly once on each reconstruction"),
                ("save", "save write count unchanged after replay and newer slot preserved"),
                ("audio", "one music voice in the mixer after opening and both seeks"),
                ("response", "recorded local HTTP reply used with no live reply available"),
                ("external", "payout callback count unchanged across all three reconstructions"),
            ):
                yield ("S16-E10", f"{fps}fps/{process}/{action}", "nonative", "tests/integration",
                       f"TestSignalRewardReplay/{fps}/{process}", detail)
    for action in ("repeat", "duplicate", "type", "cycle"):
        for version, provider, source in product(*acceptance.dimensions("G02", action)):
            case = f"{version}/{provider}/{source}"
            variant = f"{case}/{action}"
            yield ("S16-G02", variant, "nonative", "tests/docs",
                   f"TestGeneratedSettingsReferences/{case}", f"schema {variant} checked")
    for action in ("en", "ru", "id", "former", "problem", "f1"):
        for version, provider, source in product(*acceptance.dimensions("G03", action)):
            case = f"{version}/{provider}/{source}"
            variant = f"{case}/{action}"
            yield ("S16-G03", variant, "nonative", "tests/integration",
                   f"TestSettingsLookup/{case}", f"lookup {variant} checked")
    for code, package, test, label, actions in (
        ("G04", "tests/integration", "TestSettingLayers", "layers", ("desktop", "web", "quality", "preset", "user", "session")),
        ("G05", "editor/panels/projectsettings", "TestSettingPresence", "presence", ("inherit", "false", "zero", "empty", "reset")),
        ("G06", "editor/panels/projectsettings", "TestApplyAllOwnersAndUndoTogether", "owners", ("change", "undo", "redo")),
        ("G07", "tests/integration", "TestSettingsConflict", "revision", ("current", "stale", "conflict")),
        ("G08", "tests/integration", "TestSettingsDisplay", "display", ("confirm", "timeout", "hidden", "restart")),
        ("G09", "tests/integration", "TestSettingsTransfer", "transfer", ("export", "import", "new-player", "existing-player")),
        ("G10", "editor/panels/projectsettings", "TestSettingProviderReload", "provider", ("add", "migrate", "remove", "restore")),
        ("H02", "tests/integration", "TestBranchReferences", "branches", ("open", "seal", "localized")),
        ("H03", "tests/integration", "TestCodeBuildReport", "revision", ("dirty", "profile", "undo", "clean")),
        ("H04", "app/export/content", "TestDependencyCycles", "dependencies", ("document-cycle", "package-cycle")),
        ("H05", "app/export", "TestTopdownPackages", "delivery", ("declared", "missing")),
        ("H06", "app/export", "TestTopdownPackages", "delivery", ("required", "optional", "fallback")),
        ("H10", "app/export", "TestTopdownPackages", "delivery", ("full", "reduced")),
        ("H07", "tests/integration", "TestAssetRelocation", "relocation", ("move", "rename", "valid", "incompatible")),
        ("H08", "tests/integration", "TestAssetDelete", "deletion", ("conflict", "read-only")),
    ):
        for action in actions:
            for config in product(*acceptance.dimensions(code, action)):
                case = "/".join(config)
                variant = f"{case}/{action}"
                yield (f"S16-{code}", variant, "nonative", package,
                       f"{test}/{case}", f"{label} {variant} checked")
    for action in ("project", "inspector", "use", "build"):
        for version, provider, source in product(*acceptance.dimensions("H01", action)):
            case = f"{version}/{provider}/{source}"
            variant = f"{case}/{action}"
            yield ("S16-H01", variant, "nonative", "tests/integration",
                   f"TestCodeBuildReport/{case}", f"navigation {variant} checked")
    for action in ("full-10000-50000", "leaf"):
        for version, provider, source in product(*acceptance.dimensions("H09", action)):
            case = f"{version}/{provider}/{source}"
            variant = f"{case}/{action}"
            yield ("S16-H09", variant, "nonative", "asset/pipeline",
                   f"TestDependencyGraphScale/{case}", f"graph {variant} checked")
    if native_gl:
        yield from guide_cases()
        for mode in ("enabled", "missing-owner"):
            for page, version, lang in product(*acceptance.dimensions("G01", mode)):
                variant = f"{page}/{version}/{lang}/{mode}"
                yield ("S16-G01", variant, "native", "app/edit",
                       f"TestProjectSettingsNative/{version}/{lang}/{mode}", f"settings {variant} checked")
    for mode in ("headless", "nonative", "wasm", "native"):
        if mode == "native" and not native_gl:
            continue
        test = "TestModuleCombinationNative" if mode == "native" else "TestModuleCombinationMatrix"
        for action, detail in (
            ("minimal", "built and stepped the core-only project"),
            ("standard", "stepped the runtime catalog"),
            ("full", "stepped the complete built-in catalog"),
            ("pairs", "all valid module pairs present, exclusions logged by dependency"),
            ("dependency-error", "required modules removed individually, expected owner in load error"),
            ("extension", "extension registered, imported project, stepped and closed"),
        ):
            yield ("S16-F09", f"{mode}/{action}", mode, "tests/modulecheck", test, detail)
    for variant, test, observed in (
        ("cli/script", "TestScriptCaseReport", "two platformer script tests, per-case seeds match isolated executions"),
        ("editor/script", "TestCodeRunsUnsavedTests", "unsaved TestIsFloor, line 6, stale link withdrawn and rerun passed"),
        ("cli/ui", "TestUIFixtureByFile", "Last Signal keys UI plan and execution agree, wrong text at step 3 and invalid frame count at line 4 rejected"),
        ("editor/ui", "TestUIFixtureInCode", "Last Signal dirty UI plan and results link to line 4, corrected file passes without writes"),
        ("cli/scene", "TestScenarioCommands", "CLI and MCP scene_run agreed on single-reward end hash and granted mark"),
        ("editor/scene", "TestAgentRunsTheUnsavedScene", "scene_run received unsaved rename and reported both watched nodes"),
        ("cli/scenario", "TestScenarioPlanMatchesExecution", "all 12 step addresses and operations agree, pause spans frames 15 to 18"),
        ("editor/scenario", "TestCodeRunsScenario", "dirty script and test file applied, failed assertion opens line 13, rerun profiled"),
    ):
        package = "app/edit" if variant == "editor/script" else "tests/integration"
        yield ("S16-F01", variant, "nonative", package, test, observed)
    if native_gl:
        for action, message in (
            ("exact", "entire captured frame 12 equals the reference"),
            ("wrong", "one altered pixel detected, difference image written"),
            ("ci", "CI refused acceptance and preserved the original bytes"),
        ):
            yield ("S16-F06", f"native/{action}", "native", "tests/integration", "TestRewardGoldenGL", message)
        yield ("S16-F07", "native/hidden", "native", "tests/integration", "TestRewardCaptureGL",
               "different PNGs before and after teleport at the project resolution")
        for action, test, message in (
            ("range", "TestScenarioMovieGL", "frames 5–22, 0 dropped, 300 ms, repeated stereo PCM identical, silent variant checked"),
            ("after", "TestScenarioEventMoviesGL", "frames 13–18 after granted, missing marker rejected"),
            ("failure", "TestScenarioEventMoviesGL", "frames 9–12, decoded endpoints and matching audio extent"),
        ):
            yield ("S16-F08", f"native/hidden/{action}", "native", "tests/integration", test, message)
        if sys.platform.startswith("linux"):
            yield ("S16-F07", "native/visible", "window", "app/export", "TestVisibleReward",
                   "window captured the player before and after the reward")
    for driver, test, result in (
        ("editor", "TestCodeSingleReward", "Code passed all assertions in the original single-reward scenario"),
        ("cli", "TestScenarioCommands", "CLI single and suite runs agreed on 12 coins, one grant and the final hash"),
        ("headless", "TestRewardScenario", "headless reward reached 12 coins and one grant at tick 60"),
    ):
        yield ("S16-F10", "native/" + driver, "nonative", "tests/integration", test, result)
    yield ("S16-F10", "native/exported", "export", "app/export", "TestStandaloneReward",
           "release player checked ticks 11, 12, 60 and rejected debug controls")
    for target in acceptance.WEB:
        _, browser, backend = target.split("/")
        yield ("S16-F10", f"{backend}/{browser}", "browser", "app/export", "TestBrowserReward",
               f"reward scriptreload/{target}/release checked")
    for action, package, test, message in (
        ("legacy", "format/capture", "TestTenSecondRecording", "300 frames, 480000 stereo pairs, three timed pulses"),
        ("pressure", "render/recording", "TestPressurePreservesEnd", "bounded capture queue, dropped frames counted, end preserved"),
        ("full-disk", "render/recording", "TestRecordingAbort/no-space", "ENOSPC reported, feed stopped, no partial output"),
    ):
        yield ("S16-F08", f"native/hidden/{action}", "headless", package, test, message)
    for rate in (44100, 48000):
        yield ("S16-F08", f"native/hidden/minute-{rate}", "export", "modules/narrative", f"TestRecordedMinute/{rate}",
               f"{rate} Hz: 1800 frames, {rate*60} stereo pairs, 60 flashes, drift corrected, end reached")
    for action, message in (
        ("mask", "100 ignored pixels, 9900 compared and one changed pixel outside the mask"),
        ("edges", "mask boundary, critical pixel and invalid region controls checked"),
    ):
        yield ("S16-F06", f"native/{action}", "headless", "app/run", "TestGoldenRegions", message)
    yield ("S16-F07", "native/headless", "nonative", "tests/integration", "TestScenarioRejectsInvalidPlans",
           "headless capture refused before any frames ran")
    for driver in ("editor", "cli"):
        phase_test = "TestScenarioPhaseCLI" if driver == "cli" else "TestScenarioPhaseEditor"
        for action, detail in (
            ("before", "7 coins before tick 12"),
            ("after", "12 coins and one Granted signal after tick 12"),
            ("paused", "tick 4 held while paused, unresumed scenario hit frame limit"),
            ("scene", "portal reached destination, wrong target timed out on frame 42"),
        ):
            yield ("S16-F03", f"{driver}/{action}", "nonative", "tests/integration", phase_test, detail)
        for order in ("normal", "reversed", "shuffled", "separate", "parallel"):
            yield ("S16-F02", f"{driver}/{order}", "nonative", "app/edit",
                   f"TestScenarioCaseOrder/{driver}/{order}",
                   f"{order}: four stable seeds and eight independent scriptreload random draws matched")
        for action, outcome in (
            ("empty", "no matching tests reported"),
            ("invalid", "missing scenario rejected"),
            ("crash", "child exited 3"),
            ("timeout", "deadline expired and child stopped"),
            ("absent-worker", "exit 0 without report rejected"),
        ):
            if driver == "cli":
                package, test = "cmd/aego", f"TestScenarioNativeWorker/{action}"
            elif action in ("empty", "invalid"):
                package, test = "app/edit", f"TestScenarioSelection/{action}"
            else:
                subtest = "no_report" if action == "absent-worker" else action
                package, test = "app/edit", f"TestScenarioWorker/{subtest}"
            yield ("S16-F04", f"{driver}/{action}", "nonative", package, test, outcome)
        for action, detail in (
            ("select", "recorded ticks 15 through 34, player facing -1 at step 2"),
            ("edit", "changed expected facing to 99 in Code"),
            ("rerun", "editor location and CLI report agree at step 2 tick 34, expected 99 observed -1"),
        ):
            yield ("S16-F05", f"{driver}/{action}", "nonative", "tests/integration",
                   "TestCodeHistoryScenario/platformer-stable", detail)
    target = local_target()
    for action in ("supported", "unavailable"):
        if target in acceptance.DESKTOP:
            system = target.split("-")[0].replace("macos", "darwin")
            yield ("S16-D09", f"{target}/{action}", "export", "project/diagnostics/native",
                   "TestLocalCoreIdentity", f"{system} core {action} checked")
        for web in acceptance.WEB:
            variant = f"{web}/{action}"
            yield ("S16-D09", variant, "browser", "app/export", "TestBrowserDiagnostics",
                   f"diagnostics {variant} checked")
    for action in ("disabled", "approved", "offline", "revoked", "clear"):
        if target:
            yield ("S16-D10", f"{target}/{action}", "native", "core/stats", "TestDiagnosticsConsent",
                   f"metrics {action} checked")
        for web in acceptance.WEB:
            variant = f"{web}/{action}"
            yield ("S16-D10", variant, "browser", "app/export", "TestBrowserConsent",
                   f"metrics {variant} checked")
    for language in acceptance.LANG:
        for mode in ("driver", "input"):
            prefix = "driver" if mode == "driver" else "editor/input"
            key = f"{prefix}/{language}"
            suffix = f"{language}/{mode}"
            for action, result in (
                ("create", "line 3, pending label"),
                ("disable", "disabled status and label"),
                ("move", "line 4, intact source"),
                ("persist", "only original project recovers condition, log and count"),
                ("remove", "no points, clean source"),
            ):
                yield ("S16-C01", f"{key}/{action}", "nonative", "editor/panels/scripteditor",
                       f"TestGutterMoveDisableReopen/{suffix}", result)
            for action, result in (
                ("cursor", "target reached on Update 10, ordinary breakpoint preserved"),
                ("interrupted", "other breakpoint stopped first, no cursor stop after continue"),
                ("cancelled", "cancel command cleared the target, 20 updates with no stops"),
            ):
                yield ("S16-C02", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCodeRunToCursor/{suffix}/{action}", result)
            for action, result in (
                ("true", "only n=2 stopped"),
                ("false", "zero stops"),
                ("nth", "every third visit stopped at n=2,5"),
                ("log", "six ordered messages, no stops"),
                ("invalid", "six rejected calls with condition error and details"),
            ):
                yield ("S16-C03", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCodeConditions/{suffix}/{action}", result + ", six visits, sum 15 and unchanged RNG")
            for action, result in (
                ("owner", "owner 7 only, frame 11, parent found, build 8 pinned at 11 us and build 9 at 6 us"),
                ("source", "private.aes line 9 column 5, stale source and generation rejected"),
                ("chrome", "two distinct anonymous traces, one frame, 6 us script and 4 us host"),
            ):
                yield ("S16-D03", f"{key}/{action}", "nonative", "editor/panels/profiler",
                       f"TestCallComparison/{suffix}", result)
            for action in ("destroy", "change-scene"):
                yield ("S16-C06", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCodeLostCoroutine/{suffix}/{action}",
                       "one localized end message, no pending step after 70 frames, stale Continue and owner refused")
            for action, result in (
                ("pause", "held game stayed on the same tick through three 30 s deltas"),
                ("step", "one fixed tick executed and game remained held"),
                ("stop", "UI opened script, game commands disabled and time frozen through six 30 s deltas"),
                ("resume", "interrupted tick completed, no accumulated time, stale watch refused, game resumed"),
            ):
                yield ("S16-C07", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCodeFixedStep/{suffix}", result)
            for action, result in (
                ("stale", "dirty buffer and original running source opened separately"),
                ("invalid", "failed save compilation left the original paused call and source available"),
                ("fixed", "only the latest valid save applied, point moved down two lines, old source rejected"),
            ):
                yield ("S16-C08", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCodeReload/{suffix}", result)
            for action, result in (
                ("caller", "selected caller through the stack popup, exact cursor and local scope"),
                ("large", "2051 items paged by 64, oversized and stale pages rejected"),
                ("cyclic", "self-referential slice readable, inspection depth bounded"),
                ("nil", "nil reference displayed without navigation"),
            ):
                yield ("S16-C04", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCodeCaller/{suffix}", result)
            for action, result in (
                ("console", "selected the owner and returned to the exact suspended coroutine from Console"),
                ("problems", "selected the owner and returned to the exact suspended coroutine from Problems"),
                ("invalid-watch", "invalid expression and stale frame rejected, health and time conditions fired once"),
            ):
                yield ("S16-C09", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCodeCoroutineLinks/{suffix}", result)
            for action, result in (
                ("cancel", "cancelled while executing, no deferred callback or stale command executed"),
                ("close", "closed the project while stopped and released the runtime"),
                ("cycles-100", "100 different stops, dropped VM probes and profiles, all machines collected"),
            ):
                yield ("S16-C10", f"{key}/{action}", "nonative", "app/edit",
                       f"TestScriptRepeatedPlayStop/{suffix}", result)
            for action, result in (
                ("script", "isolated script fault left Play active with exact source hash, line and column"),
                ("panel", "one panel panic, disabled on subsequent draws while Play advanced"),
                ("worker", "worker panic terminated the child with nonzero status and a readable job stack"),
            ):
                yield ("S16-D05", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCrashBoundaries/{suffix}/{action}", result)
            for action, result in (
                ("legacy", "0.15.1 report opened the source at line 7 without a replay"),
                ("compatible", "saved Play checkpoint reconstructed, state matched and replay ID stayed private"),
                ("mismatch", "changed project rejected before entering Play, no world created"),
            ):
                yield ("S16-D08", f"{key}/{action}", "nonative", "app/edit",
                       f"TestCrashReplay/{suffix}", result)
            for wait in ("time", "unscaled", "frame", "fixed", "await"):
                yield ("S16-C05", f"{key}/{wait}", "nonative", "app/edit",
                       f"TestCodeCoroutineStep/{suffix}/{wait}",
                       f"{wait} at yield, same coroutine at next statement, cancelled run did not stop")
    for mode in ("native", "nonative", "wasm"):
        for variant, result in (("nested", "A self 3 ns, total 11 ns, six spans, depth zero"),
                                ("host", "t.add self 2 ns and 1 ns, total 3 ns and 1 ns, result 5")):
            yield ("S16-D01", f"{mode}/{variant}", mode, "script/vm", "TestProfilerAccountsForCallback", result)
        for variant, result in (
            ("waiting", "same coroutine resumed at tick 20 after 2.020004 s, self 2 us"),
            ("paused", "paused menu ran for 1 us with tick frozen and coroutine waiting"),
            ("stopped", "3600.000001 s stop excluded, one completed resume and no loss"),
        ):
            yield ("S16-D02", f"{mode}/{variant}", mode, "script/runtime", "TestCoroutineProfile", result)
        for variant, result in (
            ("overflow", "512 measured calls, 32 retained and 480 dropped"),
            ("off", "no recorded calls after detach, unchanged instruction count"),
            ("on", "per-type timing enabled, then detailed recording resumed"),
        ):
            yield ("S16-D04", f"{mode}/{variant}", mode, "script/runtime", "TestRecordingModes", result)
        yield ("S16-D04", f"{mode}/release", mode, "script/runtime", "TestRuntimeOmitsCallRecording",
               "64 updates in release with no VM probes, trace entries or lost events")
        for variant, test, result in (
            ("concurrent", "TestConcurrentReports", "six same-time reports with distinct names and complete manifests"),
            ("quota", "TestIncompleteCrash", "injected full disk, no broken publication, optional losses disclosed"),
            ("interrupted", "TestReportWriteInterrupted", "interrupted manifest left previous report intact"),
        ):
            yield ("S16-D06", f"{mode}/{variant}", mode, "app/crash", test, result)
        for variant, test, result in (
            ("local", "TestPrivateCrashSections", "three private sections readable locally, only summary.json shared"),
            ("sanitized", "TestShareReportAllowlist", "only frozen summary.json, no private strings or replay"),
        ):
            yield ("S16-D07", f"{mode}/{variant}", mode, "project/diagnostics/summary", test, result)


def test_batches(name, items):
    if name in ("studio-tools-artstudio-release", "export-app-export", "export-app-projects-upgrade", "browser-app-export", "window-app-export"):
        groups = {}
        legacy = {}
        legacy_test = "TestBrowserLegacyCLI" if name == "browser-app-export" else "TestLegacyExportCLI"
        for item in items:
            test = item[1]
            if test.startswith(legacy_test + "/"):
                _, game, mode = test.split("/")
                legacy.setdefault(game, {}).setdefault(mode, []).append(item)
            else:
                groups.setdefault(test, []).append(item)
        for test, batch in groups.items():
            pattern = "/".join("^" + re.escape(part) + "$" for part in test.split("/"))
            yield name + "-" + test.replace("/", "-"), pattern, batch
        # One CLI build per distinct set of remaining modes, including on resume.
        modes = {}
        for game, runs in legacy.items():
            modes.setdefault(tuple(sorted(runs)), []).append(game)
        for needed, games in modes.items():
            # Reuse both CLI versions within each batch. Bound slow Windows and browser batches.
            size = 2 if name == "browser-app-export" or sys.platform == "win32" else len(games)
            for offset in range(0, len(games), size):
                subset = games[offset:offset+size]
                batch = [item for g in subset for m in needed for item in legacy[g][m]]
                pattern = "^" + legacy_test + "$/^(" + "|".join(map(re.escape, subset)) + ")$/^(" + "|".join(needed) + ")$"
                yield name + "-legacy-" + "-".join(needed + tuple(subset)), pattern, batch
        return
    if name != "native-app-edit":
        tests = sorted({test.split("/")[0] for _, test, _ in items})
        yield name, "^(" + "|".join(tests) + ")$", items
        return
    groups = {}
    for item in items:
        test, _, profile = item[1].partition("/")
        group = profile.rsplit("-", 1)[0] if test == "TestDeveloperGuidesNative" else ""
        groups.setdefault((test, group), []).append(item)
    for (test, group), members in groups.items():
        suffix = group or test
        pattern = "^" + re.escape(test) + "$"
        if group:
            pattern += "/^" + re.escape(group) + "-[0-9]+$"
        yield name + "-" + suffix, pattern, members


def resume_batches(directory, planned):
    restored = dict(planned)
    for path in directory.glob("*.batch"):
        with path.open(encoding="utf8") as data:
            for line in data:
                row = json.loads(line, object_pairs_hook=acceptance.unique)
                key = (row["case"], row["variant"])
                if key not in planned or not row["attempts"]:
                    raise ValueError(f"unplanned batch result {key}")
                old = restored[key]["attempts"]
                n = min(len(old), len(row["attempts"]))
                if old[:n] != row["attempts"][:n]:
                    raise ValueError(f"conflicting batch history {key}")
                if len(old) < len(row["attempts"]):
                    restored[key] = row
    acceptance.reconcile(planned.values(), restored.values(), directory)
    return restored


def selection(only, *, native_gl=False, audit=False, catalog=()):
    available = list(fixtures(native_gl=native_gl))
    available.extend(catalog)
    if only is not None:
        available.extend(developer_feedback.feedback_cases())
    if audit:
        for row in acceptance.cases():
            if row["id"] in acceptance.AUDIT_CASES:
                for phase, step in product(("baseline", "candidate"), row["variants"].split()):
                    available.append((row["id"], f"{phase}/{step}", "audit", "", step, phase))
    if only is None:
        return available
    cases = [case.strip() for case in only.split(",")]
    if not all(cases) or len(cases) != len(set(cases)):
        raise ValueError("provide distinct case IDs separated by commas")
    missing = set(cases) - {case for case, *_ in available}
    if missing:
        raise ValueError("no local runner for " + ", ".join(sorted(missing)))
    return [item for item in available if item[0] in cases]


def desktop_selection(planned, target, only=None):
    if target not in acceptance.DESKTOP or target != local_target():
        raise ValueError("desktop acceptance must run on the requested host")
    ids = {c for c, _ in planned if c in ("S16-D09", "S16-D10", "S16-L06", "S16-L07") or c[4] in "IJK"}
    if only is not None:
        cases = [s.strip() for s in only.split(",")]
        if not set(cases) <= ids or len(cases) != len(set(cases)):
            raise ValueError("invalid desktop case selection")
        ids = set(cases)

    def relevant(case, variant):
        # Server and mobile are cross-platform preflight tests on the main runner.
        return (case in ids and target in variant.split("/")
                and not (case == "S16-L07" and target == "linux-amd64")
                and not variant.endswith(("/server", "/mobile")))

    expected = {key for key in planned if relevant(*key)}
    items = [entry for entry in fixtures() if relevant(*entry[:2])]
    if not expected or len(items) != len(expected) or {item[:2] for item in items} != expected:
        raise ValueError("incomplete or duplicate desktop matrix")
    return items


def capture(output, rows, *, selected=None, retry_reason=""):
    groups = {}
    for case, variant, mode, package, test, result in (fixtures() if selected is None else selected):
        row = rows[case, variant]
        if row["status"] != "PASS":
            runtime_only = (mode not in ("export", "browser") and variant.endswith("/release")
                            or case == "S16-A05" and variant.startswith("release/"))
            groups.setdefault((mode, package, runtime_only), []).append((row, test, result))

    go = subprocess.check_output(["go", "version"], text=True).strip()
    host = f"{platform.system()} {platform.release()} {platform.machine()} {go}"
    cpu = Path("/proc/cpuinfo")
    if cpu.is_file():
        model = next((s for s in cpu.read_text().splitlines() if s.startswith("model name")), "")
        host += " " + model.partition(":")[2].strip()
    for (mode, package, release), items in groups.items():
        name = mode + "-" + package.replace("/", "-") + ("-release" if release else "")
        env = dict(os.environ, SDL_AUDIO_DRIVER="dummy", SDL_AUDIODRIVER="dummy")
        if mode == "wasm":
            env.update(GOOS="js", GOARCH="wasm")
        tags = (["aego_nonative"] if mode == "nonative" else []) + (["aego_runtime"] if release else [])
        if mode in ("export", "browser", "window", "studio"):
            tags.append("aego_export_smoke")
        if package == "tests/update":
            tags.append("aego_update")
        if mode == "wasm" and package == "tests/storyreplay":
            tags.append("aego_scenario")
        graphical = mode == "native" and package in ("tests/modulecheck", "app/edit", "tests/integration")
        if graphical:
            tags.append("aego_gltest")
        flags = ["-tags", ",".join(tags)] if tags else []
        runner = []
        environment = f"{host} {mode} headless, dummy audio, temporary fixtures"
        if graphical:
            env.update(SDL_VIDEODRIVER="offscreen", LIBGL_ALWAYS_SOFTWARE="1",
                       GALLIUM_DRIVER="llvmpipe", LP_NUM_THREADS="2")
            environment = f"{host} SDL offscreen, software GL requested, dummy audio, temporary fixtures"
        if mode == "window" and not sys.platform.startswith("linux"):
            if os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted" or os.environ.get("GITHUB_ACTIONS") != "true":
                raise ValueError("desktop window checks require an isolated hosted runner")
            if os.name == "nt" and not Path(env.get("AEGO_TEST_OPENGL", "")).is_file():
                raise ValueError("expected MSYS2 Mesa driver for the Windows launch checks")
            environment = f"{host} hosted desktop, SDL window, dummy audio"
        if mode == "window" and sys.platform.startswith("linux"):
            env.update(LIBGL_ALWAYS_SOFTWARE="1", LP_NUM_THREADS="2", SDL_VIDEODRIVER="x11")
            runner = ["sh", os.path.relpath(ROOT / "tools/websmoke/private-xvfb.sh", ROOT / package)]
            environment = f"{host} private X11 display, visible SDL window, software GL requested, dummy audio"
        if package == "tests/update":
            environment += ", local update server, temporary signing key"
        if mode == "browser":
            env.pop("AEGO_EPISODE_CASE", None)
            env["AEGO_WEB_BROTLI"] = "off"
            env.update(LIBGL_ALWAYS_SOFTWARE="1", LP_NUM_THREADS="2")
            environment = f"{host}, Playwright, muted, gzip, " + subprocess.check_output(["node", "--version"], text=True).strip()
            if sys.platform.startswith("linux"):
                runner = ["sh", os.path.relpath(ROOT / "tools/websmoke/private-xvfb.sh", ROOT / package)]
        if mode == "studio":
            environment = f"{host}, isolated loopback HTTPS, temporary NSS profiles, muted Chromium and Firefox"
        if mode == "wasm":
            root = subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()
            runner = [str(Path(root) / "lib" / "wasm" / "go_js_wasm_exec")]
            environment += " Node " + subprocess.check_output(["node", "--version"], text=True).strip()
        with tempfile.TemporaryDirectory() as tmp:
            exe = Path(tmp) / ("test.exe" if os.name == "nt" else "test")
            if mode == "studio":
                cache = subprocess.check_output(["go", "env", "GOCACHE"], text=True).strip()
                runner = ["bwrap", "--unshare-net", "--die-with-parent", "--ro-bind", "/", "/",
                          "--dev", "/dev", "--proc", "/proc", "--ro-bind", str(ROOT), str(ROOT),
                          "--chdir", str(ROOT / package), "--bind", tmp, tmp, "--bind", cache, cache,
                          "--setenv", "TMPDIR", tmp, "--setenv", "GOTMPDIR", tmp, "--"]
            build = ["go", "test", "-c", *flags, "-o", str(exe), "./" + package]
            subprocess.run(build, cwd=ROOT, env=env, check=True)
            digest = acceptance.sha(exe)
            for group, pattern, batch in test_batches(name, items):
                print(group, flush=True)
                log = unused_path(output, group, ".log")
                batch_environment = environment
                if group.startswith("export-app-export-TestEditorLifetimes-"):
                    batch_environment = f"{host} SDL offscreen, Mesa llvmpipe requested, dummy audio"
                if mode == "browser" and group.startswith("browser-app-export-TestBrowserLaunchCache-"):
                    batch_environment = f"{host} private X11 display, stock browsers, muted, uncompressed HTTP"
                cmd = [*runner, str(exe), "-test.v", "-test.count=1", "-test.run=" + pattern]
                command = (shlex.join(build) + " && (cd " + package + " && " + shlex.join(cmd) + ")").replace(str(exe), '"$BIN"')
                if mode == "studio":
                    command = command.replace(tmp, '"$(dirname "$BIN")"').replace(str(ROOT), '"$SOURCE"')
                    command = 'SOURCE="$PWD" && ' + command
                if mode == "browser":
                    command = "unset AEGO_EPISODE_CASE && export AEGO_WEB_BROTLI=off LIBGL_ALWAYS_SOFTWARE=1 LP_NUM_THREADS=2 && " + command
                if mode == "window" and sys.platform.startswith("linux"):
                    command = "export SDL_VIDEODRIVER=x11 LIBGL_ALWAYS_SOFTWARE=1 LP_NUM_THREADS=2 && " + command
                if mode == "wasm":
                    command = "GOOS=js GOARCH=wasm " + command
                    env = {"PATH": os.environ["PATH"], "GOMAXPROCS": "1", "TMPDIR": tempfile.gettempdir()}
                if graphical:
                    command = ("export SDL_VIDEODRIVER=offscreen LIBGL_ALWAYS_SOFTWARE=1 "
                               "GALLIUM_DRIVER=llvmpipe LP_NUM_THREADS=2 && " + command)
                command = f'export SDL_AUDIO_DRIVER=dummy SDL_AUDIODRIVER=dummy && BIN="$(mktemp -d)/{exe.name}" && ' + command
                started = datetime.now(timezone.utc).isoformat()
                begin = time.monotonic_ns()
                extended = (mode in ("browser", "studio", "window") or package in ("tests/update", "app/projects/upgrade")
                            or group.startswith(("export-app-export-TestEditorLifetimes-", "export-app-export-TestPairedPerformance")))
                code = run_tests(cmd, ROOT / package, env, log, timeout=900 if extended else 300)
                elapsed = (time.monotonic_ns() - begin) // 1_000_000
                text = log.read_text(encoding="utf8")
                proof_log = record(log, "test-log")
                for row, test, message in batch:
                    success = code == 0 and passed(text, test)
                    if ("S16-A04" <= row["case"] <= "S16-A10" or row["case"] in ("S16-D09", "S16-D10", "S16-F08", "S16-F10", "S16-L01", "S16-L02", "S16-L03", "S16-L04", "S16-L06", "S16-L07", "S16-L08")
                            or row["variant"] == "native/visible"
                            or row["case"].startswith(("S16-G", "S16-H", "S16-I", "S16-J", "S16-K"))):
                        success = success and guide_observed(text, message)
                    status = "PASS" if success else "FAIL"
                    reason = "" if success else f"Check {test} in {log.name}, group exit {code}"
                    attempt = dict(buildId=digest, candidateId=row["sourceTree"], started=started,
                                   durationMs=elapsed, command=command, environment=batch_environment, status=status,
                                   observed=message if success else reason, reason=reason)
                    if row["attempts"]:
                        attempt["retryReason"] = retry_reason
                    path = unused_path(output, row["case"] + "-" + row["variant"].replace("/", "-"), ".json")
                    proof = {k: row[k] for k in ("case", "variant", "sourceTree", "sourceCommit", "testRevision",
                                                "planVersion", "fixture", "caseRevision")}
                    if mode == "browser":
                        parts = row["variant"].split("/")
                        if row["case"] in ("S16-A08", "S16-L08"):
                            proof["browser"] = "chromium"
                            proof["backend"] = "webgl2" if parts[-1] == "stock" else "http"
                        elif deliveries := acceptance.delivery_matrix(row):
                            proof["deliveries"] = deliveries
                        elif row["case"] == "S16-F10":
                            proof["backend"], proof["browser"] = parts
                        else:
                            i = parts.index("web")
                            proof["browser"], proof["backend"] = parts[i+1:i+3]
                    write(path, {**proof, **attempt, "checks": {test: success}, "group": group})
                    attempt["evidence"] = [proof_log, record(path, "observation")]
                    row.update(status=status, attempts=[*row["attempts"], attempt], reason=reason)
                save_batch(output, batch)


def capture_history(output, rows, selected, actions, inputs, retry):
    if not selected:
        return
    started = datetime.now(timezone.utc).isoformat()
    begin = time.monotonic_ns()
    summary = baseline.verify_cycle(ROOT, *inputs, actions)
    elapsed = (time.monotonic_ns() - begin) // 1_000_000
    path = unused_path(output, "repository", ".json")
    write(path, summary)
    audit = record(path, "repository")
    batch = []
    for case, variant, _, _, step, phase in selected:
        row = rows[case, variant]
        if row["status"] == "PASS":
            continue
        observation = unused_path(output, case + "-" + variant.replace("/", "-"), ".json")
        attempt = dict(buildId=audit["sha256"], candidateId=row["sourceTree"], started=started,
                       command="developer_capture.py --audit SOURCE REPORTS",
                       durationMs=elapsed, environment=platform.platform(), status="PASS",
                       observed=baseline.observation(summary, phase, step), reason="")
        if row["attempts"]:
            attempt["retryReason"] = retry
        fields = ("case", "variant", "sourceTree", "sourceCommit", "testRevision", "planVersion", "fixture", "caseRevision")
        write(observation, {**{k: row[k] for k in fields}, **attempt, "checks": {step: True}})
        attempt["evidence"] = [audit, record(observation, "observation")]
        row.update(status="PASS", attempts=[*row["attempts"], attempt], reason="")
        batch.append((row, step, phase))
    if batch:
        save_batch(output, batch)


def run(output, *, native_gl=False, resume="", only=None, audit=None, try_site=None, try_target=None,
        measurement=None, desktop=None, feedback_host=None):
    output = output.resolve()
    source, actions = acceptance.identity()
    planned = {(row["case"], row["variant"]): row for row in acceptance.plan(source, actions)}
    if try_target and not try_site:
        raise ValueError("--try-target requires --try-site")
    catalog = developer_try.cases(planned, try_target) if try_site else ()
    remote = None
    if feedback_host:
        if only != 'S16-L09' or desktop or try_site or audit or native_gl or resume:
            raise ValueError('--feedback-host requires a fresh S16-L09 run')
        if feedback_host == 'gitea' and measurement not in ('skips', 'cycle'):
            raise ValueError('select one Gitea job with --measurement')
        remote = developer_feedback.run_identity(feedback_host, source, os.environ)
        selected = list(developer_feedback.feedback_cases(feedback_host))
    elif desktop:
        if native_gl or audit or try_site or measurement:
            raise ValueError("--desktop accepts only --only and --resume")
        selected = desktop_selection(planned, desktop, only)
    else:
        selected = selection(only, native_gl=native_gl, audit=audit is not None, catalog=catalog)
    if measurement:
        required = "S16-L09" if measurement in ("skips", "cycle") else "S16-L08"
        if only != required:
            raise ValueError(f"--measurement requires --only {required}")
        if measurement == "cycle":
            selected = [item for item in selected if not item[1].endswith("/skips")]
        else:
            selected = [item for item in selected if item[1].endswith("/" + measurement)]
        if not selected:
            raise ValueError(f"no local runner for {measurement}")
    config = {"nativeGL": native_gl, "platform": platform.platform(),
              "go": subprocess.check_output(["go", "version"], text=True).strip()}
    if remote:
        config["ci"] = remote
    if desktop:
        config["desktop"] = desktop
    if measurement:
        config["measurement"] = measurement
    if try_site:
        try_site = try_site.resolve(strict=True)
        config["catalog"] = developer_try.identity(try_site, source, actions)
        config["target"] = try_target
    if only is not None:
        config["cases"] = sorted({case for case, *_ in selected})
    if resume:
        if not resume.strip():
            raise ValueError("describe why the run is being resumed")
        if json.loads((output / "config.json").read_bytes()) != config:
            raise ValueError("capture environment changed")
        with (output / "plan.jsonl").open(encoding="utf8") as data:
            if list(planned.values()) != [json.loads(line, object_pairs_hook=acceptance.unique) for line in data]:
                raise ValueError("source or plan changed, use a new run directory")
        rows = resume_batches(output, planned)
    else:
        output.mkdir(parents=True, exist_ok=False)
        write(output / "config.json", config)
        with (output / "plan.jsonl").open("x", encoding="utf8") as out:
            for row in planned.values():
                print(json.dumps(row, ensure_ascii=False), file=out)
        rows = {key: dict(row) for key, row in planned.items()}
    historical = [s for s in selected if s[2] == "audit"]
    if historical:
        capture_history(output, rows, historical, actions, [p.resolve(strict=True) for p in audit], resume)
    experiments = [s for s in selected if s[2] == "catalog"]
    if experiments:
        developer_try.capture(output, rows, experiments, try_site, config["catalog"], resume)
        if developer_try.identity(try_site, source, actions) != config["catalog"]:
            raise ValueError("Try site changed during execution")
    developer_feedback.capture(output, rows, [s for s in selected if s[2] == "feedback"], resume, remote)
    capture(output, rows, selected=[s for s in selected if s[2] not in ("audit", "catalog", "feedback")], retry_reason=resume)
    if acceptance.identity() != (source, actions):
        raise ValueError("source changed during execution")
    counts = acceptance.reconcile(planned.values(), rows.values(), output)
    with tempfile.NamedTemporaryFile(mode="w", dir=output, encoding="utf8", delete=False) as out:
        for row in rows.values():
            print(json.dumps(row, ensure_ascii=False), file=out)
    Path(out.name).replace(output / "results.jsonl")
    print(json.dumps(counts, sort_keys=True))
    return int(any(rows[case, variant]["status"] != "PASS" for case, variant, *_ in selected))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--desktop", choices=acceptance.DESKTOP, help="host telemetry, export, delivery and upgrade cases")
    parser.add_argument("--audit", type=Path, nargs=2, metavar=("SOURCE", "REPORTS"),
                        help="check the original checkout and archived 14/15 reports from a clean clone")
    parser.add_argument("--try-site", type=Path, help="include the Try catalog built from this source")
    parser.add_argument("--try-target", choices=("native", *acceptance.WEB), help="run only one catalog target")
    parser.add_argument("--feedback-host", choices=developer_feedback.REMOTE, help="record Linux CI timings and integration skip results for this attempt")
    parser.add_argument("--measurement", choices=("lifecycle-100", "studio", "sizes", "pairs", "skips", "cycle"), help="select one measurement for S16-L08 or the S16-L09 skip audit")
    parser.add_argument("--native-gl", action="store_true", help="include the hidden Linux OpenGL matrix")
    parser.add_argument("--resume", metavar="REASON", default="", help="reuse checked groups from this exact source and retry the rest")
    parser.add_argument("--only", metavar="CASES", help="run selected cases, e.g. S16-I01,S16-I06, retaining the full plan")
    args = parser.parse_args()
    try:
        sys.exit(run(args.directory, native_gl=args.native_gl, resume=args.resume, only=args.only, audit=args.audit,
                     try_site=args.try_site, try_target=args.try_target, measurement=args.measurement, desktop=args.desktop,
                     feedback_host=args.feedback_host))
    except (ValueError, KeyError, OSError, subprocess.SubprocessError) as exc:
        sys.exit(str(exc))

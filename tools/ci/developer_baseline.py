"""Read the archived developer baseline without putting local paths or game data in receipts."""

from collections import Counter
import csv
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess

from developer_acceptance import sha, unique
from worktree_manifest import git, inventory

RELEASE = "d836b002158c2c42e67cb468dbd0761e40d7735d"
TREE = "ae5a0f3705de3446a46773986e09cd993410ace5"
PUBLISHED = "30e530c2e5b8b341445f49009a097e77d6fca19e"
UI = "9793cf0de61a053d01e10759dc527161ec473626"
SOURCES = "eb2531f2b178301c2f6cb5b2c07831a2595834c0cb3fcb39e1fb0bc2e9d484c1"
REPORTS = "a6427de5e96186cfde947e03eda2a40e862eb846bb5d0cb39d01ebede5f2924a"
PROTECTED = "a716fae84bb96262c820ebba4af1fdd4134babd89d956f1e2caffaa6bd40a7eb"


def require(condition, message):
    if not condition:
        raise ValueError(message)


def checksums(file, expected):
    raw = file.read_bytes()
    require(hashlib.sha256(raw).hexdigest() == expected, "changed baseline inventory")
    result = {}
    for line in raw.decode().splitlines():
        checksum, name = line.split("  ", 1)
        name = name.removeprefix("./")
        require(name and name not in result and ".." not in Path(name).parts
                and not Path(name).is_absolute(), "invalid checksum path")
        result[name] = checksum
    return result


def verify_files(root, expected):
    for index, (name, checksum) in enumerate(expected.items(), 1):
        file = root / name
        require(not file.is_symlink() and file.resolve().is_relative_to(root)
                and file.is_file() and sha(file) == checksum, f"protected file {index} changed")
    return len(expected)


def verify_source(repo, base):
    expected = checksums(base / "SHA256SUMS", SOURCES)
    entries = git(repo, "ls-tree", "-rz", UI).split(b"\0")[:-1]
    require(len(entries) == len(expected), "incomplete source inventory")
    with subprocess.Popen(["git", "cat-file", "--batch"], cwd=repo,
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE) as proc:
        try:
            for entry in entries:
                info, name = entry.split(b"\t", 1)
                oid = info.split()[-1]
                proc.stdin.write(oid + b"\n")
                proc.stdin.flush()
                obj, kind, size = proc.stdout.readline().split()
                require(obj == oid and kind == b"blob", "missing baseline object")
                digest = hashlib.sha256(proc.stdout.read(int(size))).hexdigest()
                require(digest == expected[name.decode()] and proc.stdout.read(1) == b"\n",
                        "source inventory differs from the UI commit")
        finally:
            proc.stdin.close()
            proc.wait()
        require(proc.returncode == 0, "could not read baseline")
    return len(entries)


def history(repo, base):
    def ref(expr):
        return git(repo, "rev-parse", "--verify", expr).decode().strip()

    require(ref("refs/tags/v0.15.1^{commit}") == RELEASE and ref(RELEASE + "^{tree}") == TREE,
            "wrong release commit or tree")
    require(ref(UI + "^") == PUBLISHED, "wrong parent for the UI changes")
    head = ref("HEAD")
    for old, new in ((RELEASE, PUBLISHED), (UI, head)):
        git(repo, "merge-base", "--is-ancestor", old, new)
    entries = (base / "worktree").read_text().splitlines()
    require(entries[1:3] == [UI, ref(UI + "^{tree}")] and "examples/platformer/" in entries,
            "missing original checkout or ignored game")
    receipts = {}
    for name in ("gitea", "github"):
        refs = (base / (name + ".refs")).read_text().splitlines()
        require(refs == [PUBLISHED + "\trefs/heads/master", RELEASE + "\trefs/tags/v0.15.1"],
                "wrong archived remote refs")
        receipts[name] = refs
    changes = git(repo, "diff", "--name-status", PUBLISHED, UI)
    require(changes == (base / "changes").read_bytes() and len(changes.splitlines()) == 23,
            "wrong UI change set")
    require(not git(repo, "status", "--porcelain"), "candidate checkout must be clean")
    return dict(tag=RELEASE, releaseTree=TREE, originalRefs=receipts, uiRoot=UI,
                originalTree=entries[2], candidate=head, tree=ref("HEAD^{tree}"),
                candidateDigest=inventory(repo)["worktreeSHA256"],
                baselinePaths=verify_source(repo, base), uiChanges=changes.decode().splitlines(),
                afterRelease=git(repo, "diff", "--name-status", RELEASE, PUBLISHED).decode().splitlines(),
                candidateDelta=git(repo, "diff", "--shortstat", UI, head).decode().strip())


def table(root, name):
    with (root / "tables" / (name + ".csv")).open(encoding="utf-8-sig", newline="") as f:
        return list(csv.DictReader(f))


def previous(rows, stage):
    cases, passed, missing = {"14": (87, 211, 2), "15": (100, 526, 6)}[stage]
    key = ("id", "variant", "platform", "renderer")
    ids = [tuple(r[k] for k in key) for r in rows]
    require(len(set(ids)) == len(rows) and len({r["id"] for r in rows}) == cases,
            "duplicate or missing historical cases")
    require(all(r["commit"] == RELEASE and r["tree"] == TREE for r in rows), "mixed history")
    counts = Counter((r["raw_status"], r["acceptance"]) for r in rows)
    require(counts == {("PASS", "PASS"): passed, ("NOT_RUN", "ACCEPTED_BY_OWNER"): missing},
            "historical status changed")
    return dict(cases=cases, passed=passed, notRun=[k for k, r in zip(ids, rows) if r["raw_status"] == "NOT_RUN"])


def effects(entries):
    return [{"changes": False, "tolerance": 0, **item} for item in entries]


def compare_try(reports, actions):
    demos = table(reports, "try-components")
    rows = table(reports, "try")
    exported = {(r["componentID"], r["actionID"]): r for r in rows}
    declared = {(r["componentID"], action) for r in demos for action in json.loads(r["scenarioIDs"])}
    require(len(demos) == len({r["componentID"] for r in demos}) == 53 and
            len(exported) == len(rows) == 520 and set(exported) == declared == set(actions),
            "unexplained differences in component or experiment IDs")
    changes = []
    for demo in demos:
        component = demo["componentID"]
        for action in json.loads(demo["scenarioIDs"]):
            current, old = actions[component, action], exported[component, action]
            require(demo["demoID"] == old["demoID"] == current["demo"] and
                    effects(json.loads(old["expected"], object_pairs_hook=unique)) == effects(current["expected"]),
                    f"changed experiment {component}/{action}")
            if demo["identity"] != current["source"]:
                require(component == "gameui.UIRoot", f"unexplained demo change {component}")
                changes.append(action)
    require(len(changes) == 27, "missing UIRoot experiments")
    return dict(components=len(demos), experiments=len(rows), uiRootChanged=changes, revision=UI)


def inspect(repo, source, reports, actions):
    base = source / ".cache/stage16/base"
    archive = checksums(reports / "SHA256SUMS.txt", REPORTS)
    private = checksums(base / "private.hashlog", PROTECTED)
    roots = ("examples/platformer", ".cache/ui-root-v2/backup")
    found = {str(f.relative_to(source)) for name in roots for f in (source / name).rglob("*")
             if f.is_symlink() or f.is_file()}
    require(found == set(private), "private project or backup inventory changed")
    require(not git(repo, "ls-files", "examples/platformer"), "private platformer included")
    git(repo, "check-ignore", "examples/platformer/project.aego")
    snapshot = inventory(source)
    counts = dict(sourceFiles=snapshot["fileCount"], sourceDigest=snapshot["worktreeSHA256"],
                  archives=verify_files(reports, archive), ignored=verify_files(source, private))
    for name in ("14", "15", "try", "try-components"):
        require(sha(base / (name + ".csv")) == archive["tables/" + name + ".csv"], "wrong historical table")
    skipped = [line for line in (reports / "RELEASE.md").read_text().splitlines() if line.startswith("| Test")]
    require(skipped == (base / "skipped.md").read_text().splitlines(), "different CI skip list")
    names = [line.split("|")[1].strip() for line in skipped]
    tests = git(repo, "grep", "-h", "^func Test", "HEAD", "--", "tests/integration/*_test.go").decode()
    require(len(set(names)) == len(names) == 17 and
            all(len(re.findall(r"^func " + re.escape(name) + r"\(", tests, re.M)) == 1 for name in names),
            "missing or ambiguous integration tests")
    return dict(history=history(repo, base), protected=counts, skipped=names,
                stages={n: previous(table(reports, n), n) for n in ("14", "15")},
                catalog=compare_try(reports, actions), reportsDigest=REPORTS, privateDigest=PROTECTED)


def verify_cycle(repo, source, reports, actions):
    before = inspect(repo, source, reports, actions)
    checks = (source / ".cache/stage16/base/checks").read_text().splitlines()
    require(all("PASS " + name in checks for name in ("suite", "cli", "deps")), "baseline build incomplete")
    commands = [
        ["go", "test", "-count=1", "-tags", "aego_nonative", "./core/rewind", "./runtime/bundle"],
        ["go", "build", "-buildvcs=false", "-tags", "aego_nonative", "-o", os.devnull, "./cmd/aego"],
    ]
    for command in commands:
        subprocess.run(command, check=True, cwd=repo, stdout=subprocess.PIPE, text=True, timeout=300,
                       env=dict(os.environ, SDL_AUDIO_DRIVER="dummy", SDL_AUDIODRIVER="dummy"))
    after = inspect(repo, source, reports, actions)
    require(before == after, "audit inputs changed during the test and build")
    return {**after, "baselineChecks": checks, "cycle": commands}

def observation(summary, phase, step):
    history = summary["history"]
    protected = summary["protected"]
    stages = summary["stages"]
    catalog = summary["catalog"]
    details = {
        "tag": f"v0.15.1 {history['tag']} tree {history['releaseTree']}",
        "refs": f"Gitea/GitHub {PUBLISHED}, candidate {history['candidate']}",
        "local-root": f"UI Root {history['uiRoot']}, {len(history['uiChanges'])} changed paths",
        "worktree": f"{protected['sourceFiles']} tracked and untracked files unchanged across test and build",
        "ignored": f"{protected['ignored']} personal game and backup files unchanged",
        "archives": f"{protected['archives']} archived files unchanged",
        "try": f"{catalog['components']} components, {catalog['experiments']} experiments, "
               f"{len(catalog['uiRootChanged'])} UI Root actions in the changed demo",
        "skips": f"{len(summary['skipped'])} distinct historical skips matched to current tests",
    }
    for stage, data in stages.items():
        details["stage" + stage] = (f"{data['cases']} cases, {data['passed']} PASS, "
                                    f"{len(data['notRun'])} NOT_RUN accepted by owner")
    return f"{phase} {step} · {details[step]}"

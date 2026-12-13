import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import {verifyEditedArchive} from "./try-archive.mjs";

test("Try download preserves the exact edited scene and verifies every ZIP entry", t => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "try-archive-"));
    t.after(() => fs.rmSync(dir, {recursive: true, force: true}));
    const file = path.join(dir, "project.zip");
    const entry = "scenes/главная.aescene";
    const scene = "Пещера\r\n";
    execFileSync("python3", ["-c", `
import sys, zipfile
with zipfile.ZipFile(sys.argv[1], "w") as archive:
    archive.writestr(sys.argv[2], sys.stdin.buffer.read(), zipfile.ZIP_DEFLATED)
    archive.writestr("assets/basin.ldtk", "fixture-data")
`, file, entry], {input: scene});
    assert.deepEqual(verifyEditedArchive(file, entry, scene), [entry, "assets/basin.ldtk"]);
    assert.throws(() => verifyEditedArchive(file, entry, scene.trim()), /differs from the edited scene/);
    const data = fs.readFileSync(file);
    const offset = data.indexOf("fixture-data");
    assert.ok(offset > 0);
    data[offset] ^= 1;
    fs.writeFileSync(file, data);
    assert.throws(() => verifyEditedArchive(file, entry, scene), /corrupt project archive/);
});

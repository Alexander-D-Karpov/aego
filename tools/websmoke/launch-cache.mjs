import assert from "node:assert/strict";
import {createHash} from "node:crypto";
import fs from "node:fs";
import path from "node:path";

function release(dir) {
    const html = fs.readFileSync(path.join(dir, "index.html"), "utf8");
    const build = html.match(/data-build="([0-9a-f]{12})"/)?.[1];
    assert.ok(build, "missing build ID");
    const digests = {};
    for (const file of ["game.wasm", "data/manifest.aetext"]) {
        digests[file] = createHash("sha256").update(fs.readFileSync(path.join(dir,file))).digest("hex");
    }
    return {dir, build, digests};
}

// Each visit shares the origin and HTTP cache. Keep the previous release's immutable URLs live across the switch.
export function versions(first, updated) {
    const a = release(first);
    const b = release(updated);
    assert.notEqual(a.build, b.build);
    assert.notEqual(a.digests["data/manifest.aetext"], b.digests["data/manifest.aetext"]);
    return [a,b];
}

const phases = ["clean", "warm", "stale", "partial"];

export function cacheVisits(releases, result) {
    result.visits = [];
    let current = 0;
    let requests = [];
    return {
        get phase() { return phases[current]; },
        file(relative, url, res) {
            const version = url.searchParams.get("v");
            const active = releases[Number(current >= 2)];
            const output = releases.find(item => item.build === version) || active;
            if (version && ["game.wasm","loader.js","data/manifest.aetext","data/files.json"].includes(relative)) {
                requests.push({file:relative, version});
                // Do not retain the updated manifest on the first visit. The next load must repair the gap.
                if (current === 2 && relative === "data/manifest.aetext") res.setHeader("Cache-Control", "no-store");
                else res.setHeader("Cache-Control", "public, max-age=3600, immutable");
            }
            return output.dir;
        },
        ready(event) {
            const {build, digests} = releases[Number(current >= 2)];
            result.visits.push({phase:phases[current],build,requests});
            assert.equal(event.phase, phases[current]);
            assert.equal(event.build, build);
            assert.ok(requests.every(req => req.version === build), "mixed versions");
            const fetched = name => requests.some(req => req.file === name);
            if (current === 0 || current === 2) {
                for (const file of ["game.wasm","loader.js","data/manifest.aetext","data/files.json"]) {
                    assert.ok(fetched(file), phases[current] + ": missing network request for " + file);
                }
            } else {
                assert.ok(!fetched("loader.js"), "expected HTTP cache hit on loader.js");
                assert.equal(fetched("data/manifest.aetext"), current === 3, "unexpected manifest fetch");
            }
            assert.deepEqual(result.served, digests);
            requests = [];
            if (current < phases.length - 1) return phases[++current];
            return "";
        },
    };
}

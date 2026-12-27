import assert from "node:assert/strict";
import test from "node:test";
import {checkTryNavigation} from "./try-navigation.mjs";

const page = build => ({url: () => "https://example.org/ref/audio.AudioZone2D", evaluate: async () => build});
const response = status => ({status: () => status, ok: () => status >= 200 && status < 300});

test("Firefox can revalidate a Try page from the verified build", async () => {
    for (const status of [200, 304]) {
        await checkTryNavigation(page("current"), response(status), "current");
        for (const build of ["old", undefined]) {
            await assert.rejects(checkTryNavigation(page(build), response(status), "current"), /build mismatch/);
        }
    }
});

test("a build marker cannot excuse failed navigation or an unverified cached page", async () => {
    for (const result of [null, response(301), response(404), response(502)]) {
        await assert.rejects(checkTryNavigation(page("current"), result, "current"), /page unavailable/);
    }
    await assert.rejects(checkTryNavigation(page("current"), response(304)), /build mismatch/);
    await checkTryNavigation(page(), response(200));
});

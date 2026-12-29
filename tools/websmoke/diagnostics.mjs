import assert from "node:assert/strict";
import {players} from "./players.mjs";

const base = process.argv[2];

for (const {type, options, key, backend} of players()) {
    const browser = await type.launch(options);
    try {
        const page = await browser.newPage();
        const requests = [], output = [], errors = [];
        page.on("pageerror", error => errors.push(error.message));
        page.on("console", message => output.push(message.text()));
        await page.route("**/*", route => {
            const url = route.request().url();
            requests.push(url);
            if (![base + "/", base + "/wasm_exec.js", base + "/stats.wasm"].includes(url)) {
                return route.abort();
            }
            return route.continue();
        });
        await page.goto(base);
        const result = await page.evaluate(async () => {
            const canvas = document.createElement("canvas");
            const renderer = canvas.getContext("webgl2") ? "webgl2" : canvas.getContext("2d") ? "canvas2d" : "";
            // Keep the test runner's final stdout callback outside wasm_exec's active Go call.
            const write = fs.write.bind(fs);
            fs.write = (fd,buf,offset,length,pos,done) => {
                write(fd,buf,offset,length,pos,(...args) => queueMicrotask(() => done(...args)));
            };
            const go = new Go();
            go.argv = ["stats.test", "-test.run=^TestDiagnostics(Consent|Bounds)$", "-test.v"];
            go.env = {GOMAXPROCS:"1"};
            let exit;
            go.exit = code => {exit = code;};
            const bytes = await (await fetch("/stats.wasm")).arrayBuffer();
            const {instance} = await WebAssembly.instantiate(bytes, go.importObject);
            await go.run(instance);
            go._scheduledTimeouts?.forEach(id => clearTimeout(id));
            return {renderer, exit};
        });
        assert.equal(result.renderer, backend);
        assert.equal(result.exit, 0, output.join("\n").slice(-1200));
        assert.deepEqual(errors, []);
        assert.deepEqual(requests, [base + "/", base + "/wasm_exec.js", base + "/stats.wasm"]);
        for (const name of ["Consent", "Bounds"]) {
            assert.ok(output.some(line => line.includes("--- PASS: TestDiagnostics" + name + " ")), output.join("\n"));
        }
        for (const action of ["disabled", "approved", "offline", "revoked", "clear"]) {
            const marker = "metrics " + action + " checked";
            assert.equal(output.filter(line => line.endsWith(": " + marker)).length, 1, output.join("\n"));
            console.log("metrics web/" + key + "/" + action + " checked");
        }
    } finally {
        await browser.close();
    }
}

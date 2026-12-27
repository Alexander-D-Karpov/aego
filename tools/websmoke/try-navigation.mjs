export async function checkTryNavigation(page, response, expectedBuild) {
    const status = response?.status();
    if (!response?.ok() && status !== 304) {
        throw new Error(`component page unavailable: HTTP ${status ?? "no response"} at ${page.url()}`);
    }
    // Firefox can expose the 304 for a revalidated document even though its cached DOM is ready.
    if (expectedBuild === undefined && status !== 304) return;
    const build = await page.evaluate(() => document.querySelector('meta[name="aego-docs-build"]')?.content);
    if (!expectedBuild || build !== expectedBuild) {
        throw new Error(`component page build mismatch at ${page.url()}: expected ${expectedBuild}, got ${build}`);
    }
}

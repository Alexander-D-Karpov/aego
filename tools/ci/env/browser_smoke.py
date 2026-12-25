"""Smoke the image's two real browser executables using an isolated display."""

from playwright.sync_api import sync_playwright


def check_audio(page):
    page.evaluate("""() => {
        const button = document.createElement('button');
        button.textContent = 'Start audio';
        button.onclick = async () => {
            const context = new AudioContext();
            const source = context.createOscillator();
            const analyser = context.createAnalyser();
            source.connect(analyser).connect(context.destination);
            source.start();
            await context.resume();
            const samples = new Float32Array(1024);
            function check() {
                analyser.getFloatTimeDomainData(samples);
                if (context.currentTime > 0 && samples.some(v => v > 0.5)) {
                    source.stop();
                    context.close().then(() => button.textContent = 'Audio passed');
                } else {
                    requestAnimationFrame(check);
                }
            }
            check();
        };
        document.body.appendChild(button);
    }""")
    page.get_by_text('Start audio').click()
    page.get_by_text('Audio passed').wait_for(timeout=10000)


def main():
    print('browser smoke: starting Playwright driver', flush=True)
    with sync_playwright() as playwright:
        for name in ('chromium', 'firefox'):
            print(name + ': launching', flush=True)
            browser_type = getattr(playwright, name)
            options = {'headless': False, 'timeout': 30000}
            if name == 'chromium':
                options['args'] = ['--no-sandbox', '--mute-audio']
            else:
                options['firefox_user_prefs'] = {'media.volume_scale': '0.0'}
            browser = browser_type.launch(**options)
            try:
                print(name + ': rendering', flush=True)
                page = browser.new_page()
                page.set_default_timeout(30000)
                page.set_content('<title>Aego CI environment</title><p>ready</p>', timeout=30000)
                if page.title() != 'Aego CI environment' or page.locator('p').inner_text() != 'ready':
                    raise RuntimeError(name + ' did not render the smoke page')
                check_audio(page)
                print(name + ': browser smoke passed', flush=True)
            finally:
                print(name + ': closing', flush=True)
                browser.close()
    print('browser smoke: driver closed', flush=True)


if __name__ == '__main__':
    main()

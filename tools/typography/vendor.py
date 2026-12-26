"""Refresh portable text dependencies by exact Go module checksum, without changing the game module."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
DEST = ROOT / 'render/text/internal/typelib'
PREFIX = 'go.akarpov.ru/aego/render/text/internal/typelib/'
MODULES = {
    'github.com/go-text/typesetting': (
        'v0.3.5', 'h1:XZPUooClHY0Vf/rFyUyuPRNEkawARaFzLMQcXLSEyPk=', 'typesetting',
        'bidi di language font font/opentype font/opentype/tables font/cff font/cff/interpreter '
        'internal/unicodedata harfbuzz shaping segmenter',
        ['LICENSE', 'harfbuzz/LICENSE']),
    'golang.org/x/image': (
        'v0.23.0', 'h1:HseQ7c2OpPKTPVzNjG5fwJsOTCiiwS4QdsYi5XU6H68=', 'ximage',
        'ccitt tiff tiff/lzw math/fixed vector', ['LICENSE', 'PATENTS']),
}


def normalize(text):
    return '\n'.join(line.rstrip() for line in text.strip().split('\n')) + '\n'


def collect(temp):
    out = {}
    for module, (version, checksum, prefix, packages, notices) in MODULES.items():
        meta = json.loads(subprocess.check_output(
            ['go', 'mod', 'download', '-json', module + '@' + version],
            cwd=temp, env=dict(os.environ, GOWORK='off')))
        if meta['Sum'] != checksum:
            raise RuntimeError('unexpected content for ' + module)
        src = Path(meta['Dir'])
        for filename in notices:
            out[Path(prefix, filename)] = normalize((src / filename).read_text())
        for package in packages.split():
            for path in sorted((src / package).glob('*.go')):
                if path.name.endswith('_test.go') or path.name in ('gen.go', 'acc_amd64.go', 'fuzz.go'):
                    continue
                code = path.read_text()
                if path.name == 'acc_other.go':
                    code = re.sub(r'^//go:build .*\n', '', code, flags=re.M)
                if '//go:build' in code:
                    raise RuntimeError('inspect build constraints in ' + str(path))
                for external, (_, _, local, _, _) in MODULES.items():
                    code = code.replace('"' + external + '/', '"' + PREFIX + local + '/')
                out[Path(prefix, package, path.name)] = normalize(code)
    return out


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--write', action='store_true')
    args = parser.parse_args()
    unicode_text = (DEST / 'Unicode.txt').read_bytes()
    if hashlib.sha256(unicode_text).hexdigest() != 'e7a93b009565cfce55919a381437ac4db883e9da2126fa28b91d12732bc53d96':
        raise RuntimeError('review the Unicode notice from https://www.unicode.org/license.txt')
    with tempfile.TemporaryDirectory() as temp:
        expected = collect(temp)
        for file, code in expected.items():
            path = Path(temp, file)
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(code)
        subprocess.run(['gofmt', '-w', temp], check=True)
        for file in expected:
            data = Path(temp, file).read_bytes()
            target = DEST / file
            if args.write:
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(data)
            if target.read_bytes() != data:
                raise RuntimeError('outdated vendored file: ' + str(file))
        for prefix in ('typesetting', 'ximage'):
            for file in (DEST / prefix).rglob('*'):
                if file.is_file() and file.relative_to(DEST) not in expected:
                    raise RuntimeError('inspect stale file: ' + str(file))
        print('Verified', len(expected), 'files')


if __name__ == '__main__':
    main()

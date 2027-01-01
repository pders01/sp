"""Package the tracked Apple Silicon build. Never stamp the working tree."""

import hashlib
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile


ARCHIVE = 'sp_Darwin_arm64.tar.gz'
FILES = ('LICENSE', 'README.md', 'docs/blood-transition.md', 'docs/release-notes.md',
         'scripts/migrate_pages.py')
NUMBER = r'(?:0|[1-9][0-9]*)'
STABLE = rf'v{NUMBER}\.{NUMBER}\.{NUMBER}'
CANDIDATE = 'sp (Blood 0.0.28, unreleased candidate)'


def version(tag, *, stable=False):
    suffix = '' if stable else rf'(?:-(?:alpha|beta|rc)\.{NUMBER})?'
    if not re.fullmatch(STABLE + suffix, tag):
        raise ValueError(f'Unsupported release tag: {tag!r}')
    return tag[1:]


def output(*args, cwd=None):
    return subprocess.check_output(args, cwd=cwd, text=True).strip()


def build(tag, dest, offline=False):
    label = f'sp {version(tag)} (Blood 0.0.28)'
    dest.mkdir()  # No mixing new and stale assets.
    with tempfile.TemporaryDirectory() as tmp:
        src = Path(tmp).resolve()
        subprocess.run(['git', 'checkout-index', '--all', f'--prefix={src}/'], check=True)
        main = src / 'main.blood'
        code = main.read_text()
        if code.count(CANDIDATE) != 1:
            raise ValueError('Missing or ambiguous candidate version')
        main.write_text(code.replace(CANDIDATE, label))
        flags = ['--offline'] if offline else []
        store = output('nix', *flags, '--extra-experimental-features', 'nix-command flakes',
                       'build', '--no-link', '--no-write-lock-file', '--print-out-paths',
                       f'path:{src}#sp', cwd=src)
        binary = Path(store) / 'bin/sp'
        if output(binary, '--version') != label or output('lipo', '-archs', binary) != 'arm64':
            raise ValueError('Wrong executable version or architecture')
        subprocess.run(['codesign', '--verify', '--strict', binary], check=True)
        deps = output('otool', '-L', binary).splitlines()[1:]
        if not deps or not all(d.strip().startswith(('/usr/lib/', '/System/Library/')) for d in deps):
            raise ValueError('Unexpected runtime dependency')
        archive = dest / ARCHIVE
        with tarfile.open(archive, 'x:gz') as tar:
            tar.add(binary, 'sp', recursive=False)
            for name in FILES:
                tar.add(src / name, name, recursive=False)
        # Exercise the actual archive, not the compiler's output path.
        probe = src / 'probe'
        with tarfile.open(archive) as tar:
            tar.extract('sp', probe, filter='data')
        if output(probe / 'sp', '--version') != label:
            raise ValueError('Archive version mismatch')
        env = dict(os.environ, HOME=str(probe), SP_PAGES=str(probe / 'pages'))
        subprocess.run([probe / 'sp', 'append', '2000-02-29', '--section', 'Test', '--', 'ok'],
                       check=True, env=env)
        if b'- ok' not in subprocess.check_output([probe / 'sp', 'read', '2000-02-29'], env=env):
            raise ValueError('Archive readback failed')
        shutil.copyfile(src / 'docs/release-notes.md', dest / 'notes.md')
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    (dest / 'checksums.txt').write_text(f'{digest}  {ARCHIVE}\n')


if __name__ == '__main__':
    if len(sys.argv) not in (3, 4) or sys.argv[3:] not in ([], ['--offline']):
        sys.exit('usage: release.py vX.Y.Z NEW_DESTINATION [--offline]')
    build(sys.argv[1], Path(sys.argv[2]), offline='--offline' in sys.argv)

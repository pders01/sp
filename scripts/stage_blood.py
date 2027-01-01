"""Stage a machine-local sp-blood candidate. Only run with trusted local binaries."""

import argparse
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parents[1]
VERSION = b'sp (Blood 0.0.28, unreleased candidate)\n'
LAUNCHER = r'''#!/bin/sh
set -eu
fail() { echo 'sp-blood: incomplete or unsafe candidate; run the original bin/sp-blood' >&2; exit 1; }
[ ! -L "$0" ] || fail
case "$0" in */*) bin=${0%/*} ;; *) fail ;; esac
lib=$(CDPATH= cd -P -- "$bin/../libexec" && pwd -P) || fail
case "$lib" in *:*|*[[:cntrl:]]*) fail ;; esac
[ ! -L "$bin/../libexec" ] && [ ! -L "$lib/renderer" ] || fail
for tool in "$lib/sp" "$lib/renderer/mdv"; do
    [ -f "$tool" ] && [ -x "$tool" ] && [ ! -L "$tool" ] || fail
done
PATH="$lib/renderer${PATH:+:$PATH}" exec "$lib/sp" "$@"
'''


def copy_binary(source, output):
    if not source.is_absolute() or not stat.S_ISREG(source.lstat().st_mode):
        raise ValueError('supply absolute paths to regular executables, not links')
    with os.fdopen(os.open(source, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW), 'rb') as src:
        mode = os.fstat(src.fileno()).st_mode
        if not stat.S_ISREG(mode) or mode & 0o022 or not os.access(source, os.X_OK):
            raise ValueError('input must be executable and not writable by group or others')
        with output.open('xb') as target:
            shutil.copyfileobj(src, target)
            os.fchmod(target.fileno(), 0o700)


def verify(stage, home):
    # Only the synthetic fixture reaches either executable. No caller PATH,
    # settings, loader overrides or editor variables in the probe environment.
    env = dict(HOME=str(home), TMPDIR=str(home), SP_PAGES=str(home / 'pages'),
               PATH='/usr/bin:/bin', LC_ALL='C', TERM='xterm-256color')

    def run(*args, data=b''):
        return subprocess.run(args, input=data, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                              cwd=home, env=env, timeout=10, check=True).stdout

    if run(stage / 'bin/sp-blood', '--version') != VERSION:
        raise ValueError('expected the unreleased sp Blood 0.0.28 candidate')
    sample = b'# SPRING\n\nA **small** sample page with enough words to wrap.\n'
    for color in ('never', 'always'):
        raw = run(stage / 'libexec/renderer/mdv', '--stdout', '--layout', 'terminal',
                  '--width', '24', '--color', color, '-', data=sample)
        text = re.sub(rb'\x1b\[[0-9;:]*m', b'', raw)
        if ((raw != text) != (color == 'always') or re.search(rb'[^ -~\n]', text)
                or any(len(row) > 24 for row in text.splitlines())
                or b' '.join(text.split()) != b'SPRING A small sample page with enough words to wrap.'):
            raise ValueError('mdv failed the terminal layout, width or color probe')


def stage_pair(sp, mdv, dest):
    dest = dest.absolute()
    if os.path.lexists(dest):
        raise ValueError('destination already exists; choose a fresh name')
    if any(re.search(r'[:\x00-\x1f\x7f]', str(p)) for p in (dest, dest.resolve())):
        raise ValueError('candidate paths cannot contain colons or controls')
    with tempfile.TemporaryDirectory(prefix='.sp-stage-', dir=dest.parent) as work:
        stage = Path(work).resolve()
        for name in ('bin', 'libexec', 'libexec/renderer', 'home'):
            (stage / name).mkdir(mode=0o700)
        copy_binary(sp, stage / 'libexec/sp')
        copy_binary(mdv, stage / 'libexec/renderer/mdv')
        launcher = stage / 'bin/sp-blood'
        launcher.write_text(LAUNCHER, encoding='ascii')
        launcher.chmod(0o700)
        verify(stage, stage / 'home')
        for source in (ROOT / 'scripts/migrate_pages.py', ROOT / 'docs/blood-transition.md', ROOT / 'LICENSE'):
            shutil.copyfile(source, stage / source.name)
            (stage / source.name).chmod(0o600)

        # No replace/rename over an existing directory, even an empty one.
        # Link only verified files, publishing the launcher last.
        dest.mkdir(mode=0o700)
        for name in ('bin', 'libexec', 'libexec/renderer'):
            (dest / name).mkdir(mode=0o700)
        for name in ('libexec/sp', 'libexec/renderer/mdv', 'migrate_pages.py', 'blood-transition.md',
                     'LICENSE', 'bin/sp-blood'):
            os.link(stage / name, dest / name, follow_symlinks=False)


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument('--sp', required=True, type=Path)
    parser.add_argument('--mdv', required=True, type=Path)
    parser.add_argument('dest', metavar='DEST', type=Path)
    args = parser.parse_args()
    try:
        stage_pair(args.sp, args.mdv, args.dest)
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        reason = str(error) if isinstance(error, ValueError) else 'copy, launch or capability check failed'
        print(f'stage: {reason}; inspect any partial directory before retrying', file=sys.stderr)
        return 1
    print(f'Machine-local candidate: {args.dest.absolute()}/bin/sp-blood')
    return 0


if __name__ == '__main__':
    sys.exit(main())

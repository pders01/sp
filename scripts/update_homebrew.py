"""Advance the existing sp tap from a downloaded, stable release."""

import hashlib
from pathlib import Path
import re
import sys
import tarfile

from release import ARCHIVE, FILES, version


# One intentional conversion of the exact 0.27.0 multi-platform Go formula.
LEGACY = 'a723858b57bd80bc6a2781f2446b41ef02812677386138989649b65187bf6fd7'
TEMPLATE = Path(__file__).with_name('sp.rb.in')


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def update(tag, assets, formula):
    release = version(tag, stable=True)
    if formula.is_symlink() or not formula.is_file():
        raise ValueError('Expected an existing regular formula')
    original = formula.read_bytes()
    versions = re.findall(rb'^\s*version "([^"]+)"$', original, re.M)
    if len(versions) != 1 or b'class Sp < Formula\n' not in original:
        raise ValueError('Unexpected formula')
    current = version('v' + versions[0].decode(), stable=True)
    if tuple(map(int, release.split('.'))) < tuple(map(int, current.split('.'))):
        raise ValueError('Refusing to downgrade the formula')
    if sha256(original) != LEGACY and not original.startswith(b'# Maintained by the sp release workflow.'):
        raise ValueError('Unrecognized tap formula; review before converting')

    archive = assets / ARCHIVE
    digest = sha256(archive.read_bytes())
    if (assets / 'checksums.txt').read_bytes() != f'{digest}  {ARCHIVE}\n'.encode():
        raise ValueError('Checksum mismatch')
    with tarfile.open(archive, 'r:gz') as tar:
        if tar.getnames() != ['sp', *FILES] or not all(m.isfile() and m.size for m in tar):
            raise ValueError('Unexpected release contents')
        if not tar.getmember('sp').mode & 0o111:
            raise ValueError('Missing executable bit')

    rendered = TEMPLATE.read_text().replace('@VERSION@', release).replace('@SHA256@', digest).encode()
    if original == rendered:
        return
    if current == release:
        raise ValueError('Refusing to replace an already published version')
    formula.write_bytes(rendered)


if __name__ == '__main__':
    if len(sys.argv) != 4:
        sys.exit('usage: update_homebrew.py vX.Y.Z RELEASE_DIR FORMULA_PATH')
    update(sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3]))

"""Offline release policy checks, using a disposable formula and tiny archives."""

import io
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

from release import ARCHIVE, FILES, version
from update_homebrew import sha256, update


class Release(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.assets = Path(tmp.name)
        self.formula = self.assets / 'sp.rb'
        self.legacy = b'class Sp < Formula\n  version "0.27.0"\nend\n'
        self.formula.write_bytes(self.legacy)
        legacy = patch('update_homebrew.LEGACY', sha256(self.legacy))
        legacy.start()
        self.addCleanup(legacy.stop)
        self.archive()

    def archive(self, files=FILES, payload=b'test'):
        path = self.assets / ARCHIVE
        with tarfile.open(path, 'w:gz') as tar:
            for name in ('sp', *files):
                info = tarfile.TarInfo(name)
                info.size = len(payload)
                info.mode = 0o755
                tar.addfile(info, io.BytesIO(payload))
        self.digest = sha256(path.read_bytes())
        (self.assets / 'checksums.txt').write_text(f'{self.digest}  {ARCHIVE}\n')

    def reject(self, tag):
        before = self.formula.read_bytes()
        with self.assertRaises(ValueError):
            update(tag, self.assets, self.formula)
        self.assertEqual(self.formula.read_bytes(), before)

    def test_only_stable_versions_reach_the_tap(self):
        for tag in ('v1.0.0-rc.2', 'v1.2.3-beta.1', 'v0.28.0-alpha.0'):
            self.assertEqual(version(tag), tag[1:])
            self.reject(tag)
        for tag in ('1.2.3', 'v01.0.0', 'v1.0', 'v1.0.0\n', 'v1.0.0;echo', 'v1.0.0-rc'):
            with self.assertRaises(ValueError):
                version(tag)

    def test_bootstrap_and_noop_retry(self):
        update('v0.28.0', self.assets, self.formula)
        text = self.formula.read_text()
        self.assertIn(f'/v0.28.0/{ARCHIVE}"', text)
        self.assertIn(f'sha256 "{self.digest}"', text)
        self.assertIn('depends_on "pders01/md/mdv" => :recommended', text)
        self.assertIn('if build.with? "mdv"', text)
        self.assertIn('write_env_script', text)
        self.assertIn('else\n      bin.install "sp"\n    end', text)
        mtime = self.formula.stat().st_mtime_ns
        update('v0.28.0', self.assets, self.formula)
        self.assertEqual(self.formula.stat().st_mtime_ns, mtime)

    def test_numeric_upgrade_no_downgrade_or_replacing_a_release(self):
        update('v0.29.0', self.assets, self.formula)
        update('v0.100.0', self.assets, self.formula)
        self.reject('v0.99.0')
        self.archive(payload=b'different')
        self.reject('v0.100.0')

    def test_reject_unknown_formula(self):
        self.formula.write_bytes(self.legacy + b'# unexpected customization\n')
        self.reject('v0.28.0')

    def test_reject_wrong_checksum_or_members(self):
        (self.assets / ARCHIVE).write_bytes(b'wrong')
        self.reject('v0.28.0')
        self.archive(files=('mdv',))
        self.reject('v0.28.0')


if __name__ == '__main__':
    unittest.main()

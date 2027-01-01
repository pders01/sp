"""Read-only recovery against isolated 6B-shaped bundles and actual editor output."""

import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import uuid


if len(sys.argv) < 2:
    raise SystemExit(f'usage: {sys.argv[0]} PATH_TO_SP [unittest options]')
SP = Path(sys.argv.pop(1)).resolve(strict=True)
DAY = '2024-02-29'
OLD, NEW, LIVE = b'original secret\n', b'draft secret\n', b'current secret\n'


class Recover(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve()
        self.pages = self.home / 'my pages'
        self.page = self.pages / f'{DAY}.md'
        self.store = self.home / '.sp'
        self.drafts = self.store / 'drafts'
        self.env = dict(HOME=str(self.home), SP_PAGES=str(self.pages), PATH=str(self.home),
                        EDITOR=str(self.home / 'editor'))

    def invoke(self, *args, status=0):
        p = subprocess.run([SP, *args], env=self.env, cwd=self.home, timeout=5,
                           stdin=subprocess.DEVNULL, capture_output=True)
        self.assertEqual(p.returncode, status, p.stderr)
        self.assertNotIn(b'secret', p.stderr)
        if status or '--list' in args:
            self.assertNotIn(b'secret', p.stdout)
        return p

    def fixture(self, base=OLD, draft=NEW, current=LIVE, root=None):
        root = root or self.pages
        folder = self.drafts / f'{DAY}-{uuid.uuid4()}'
        for path in [root, self.store, self.drafts, folder]:
            path.mkdir(mode=0o700, exist_ok=True)
        if current is not None:
            (root / self.page.name).write_bytes(current)
        for name, data in [('target', os.fsencode(root / self.page.name)),
                           ('base.absent' if base is None else 'base.md', base or b''),
                           (self.page.name, draft)]:
            file = folder / name
            file.write_bytes(data)
            file.chmod(0o600)
        return folder

    def test_no_creation_or_launch_and_strict_operands(self):
        self.assertFalse(self.invoke('recover', '--list').stdout)
        self.invoke('recover', DAY, status=1)
        for args in [[], ['--list', DAY], ['today'], ['2024-2-29'], ['2023-02-29'],
                     [DAY, '../dir'], [DAY, str(uuid.uuid4()).upper()], [DAY, '12345678'],
                     [DAY, str(uuid.uuid4()), 'other']]:
            self.invoke('recover', *args, status=2)
        self.assertEqual(list(self.home.iterdir()), [])

    def test_real_conflict_review_is_read_only(self):
        self.pages.mkdir(mode=0o700)
        self.page.write_bytes(OLD)
        editor = Path(self.env['EDITOR'])
        editor.write_text(f'#!{sys.executable}\nimport sys\nfrom pathlib import Path\n'
                          f'Path(sys.argv[1]).write_bytes({NEW!r})\nPath({str(self.page)!r}).write_bytes({LIVE!r})\n')
        editor.chmod(0o700)
        self.invoke('edit', DAY, status=3)
        folder, = self.drafts.iterdir()
        uid = folder.name[11:]
        for program in [editor, self.home / 'diff', self.home / 'mdv']:
            program.write_text(f'#!{sys.executable}\nfrom pathlib import Path\nPath("unexpected").touch()\n')
            program.chmod(0o700)
        def snapshot():
            return {p: (p.stat().st_ino, p.stat().st_mode, p.stat().st_mtime_ns, p.read_bytes())
                    for p in self.home.rglob('*') if p.is_file()}
        before = snapshot()
        listing = self.invoke('recover', '--list').stdout
        self.assertEqual(listing, f'{DAY} {uid} (may be active)\n'.encode())
        for args in [(DAY,), (DAY, uid)]:
            out = self.invoke('recover', *args).stdout
            self.assertEqual(out.count(listing), 1)
            self.assertIn(b'--- original\n+++ draft\n@@', out)
            self.assertIn(b'-original secret\n+draft secret\n\n--- original\n+++ current\n@@', out)
            self.assertIn(b'+current secret', out)
            self.assertIn(b'sp edit ' + DAY.encode(), out)
            self.assertIn(os.fsencode(folder / self.page.name), out)
        self.assertEqual(snapshot(), before)
        self.assertEqual(list(self.store.iterdir()), [self.drafts])

    def test_scope_and_explicit_selector_never_guess(self):
        a = self.fixture()
        other = self.fixture(root=self.home / 'elsewhere')
        self.env['SP_PAGES'] += '//.'
        self.assertNotIn(other.name[11:].encode(), self.invoke('recover', '--list').stdout)
        self.invoke('recover', DAY, other.name[11:], status=1)
        self.invoke('recover', DAY)
        b = self.fixture(draft=b'second secret\n')
        self.assertIn(b'--list', self.invoke('recover', DAY, status=2).stderr)
        self.assertIn(b'+draft secret', self.invoke('recover', DAY, a.name[11:]).stdout)
        self.assertIn(b'+second secret', self.invoke('recover', DAY, b.name[11:]).stdout)
        self.invoke('recover', DAY, str(uuid.uuid4()), status=1)

    def test_unchanged_and_missing_vs_empty(self):
        for base, draft, current, expected in [
                (None, b'', None, b'original: absent, draft: empty, current: absent'),
                (b'', b'', None, b'original: empty, draft: empty, current: deleted'),
                (None, b'', b'', b'original: absent, draft: empty, current: empty'),
                (OLD, OLD, OLD, b'No text changes.')]:
            self.page.unlink(missing_ok=True)
            uid = self.fixture(base, draft, current).name[11:]
            out = self.invoke('recover', DAY, uid).stdout
            self.assertIn(expected, out)
            self.assertNotIn(b'@@', out)
            if b'deleted' in expected:
                self.assertIn(b'intend to recreate', out)
            self.assertEqual(self.page.exists(), current is not None)

    def test_terminal_controls_sanitized_but_utf8_preserved(self):
        self.fixture(draft='café 📝\t\x1b]52;evil\x07\x9b\r\u202e\n'.encode())
        text = self.invoke('recover', DAY).stdout.decode()
        self.assertIn('café 📝', text)
        self.assertIn('␍', text)
        self.assertFalse(any((ord(c) < 32 and c != '\n') or 127 <= ord(c) <= 159 or c == '\u202e' for c in text))

    def test_no_follow_for_bundle_ancestors_and_files(self):
        folder = self.fixture()
        for path in [self.store, self.drafts, folder, folder / 'target', folder / 'base.md',
                     folder / self.page.name, self.pages, self.page]:
            with self.subTest(path=path.name):
                moved = self.home / 'moved'
                path.rename(moved)
                path.symlink_to(moved)
                self.invoke('recover', '--list', status=1)
                self.invoke('recover', DAY, status=1)
                self.assertTrue(path.is_symlink())
                path.unlink()
                moved.rename(path)
        alias = self.home / 'home-link'
        alias.symlink_to(self.home)
        self.env['HOME'] = str(alias)
        self.invoke('recover', DAY, status=1)

    def test_permissions_aliases_nonregulars_and_malformed_baselines(self):
        folder = self.fixture()
        for path in [self.drafts, folder, folder / 'target', folder / 'base.md', folder / self.page.name]:
            mode = path.stat().st_mode & 0o777
            path.chmod(mode | 0o044)
            self.invoke('recover', DAY, status=1)
            self.assertEqual(path.stat().st_mode & 0o777, mode | 0o044)
            path.chmod(mode)
        for path in [folder / 'target', folder / 'base.md', folder / self.page.name, self.page]:
            copy = self.home / 'copy'
            os.link(path, copy)
            self.invoke('recover', DAY, status=1)
            copy.unlink()
        marker = folder / 'base.absent'
        marker.touch(mode=0o600)
        self.invoke('recover', DAY, status=1)
        (folder / 'base.md').unlink()
        marker.write_bytes(b'wrong')
        self.invoke('recover', DAY, status=1)
        marker.write_bytes(b'')
        draft = folder / self.page.name
        draft.unlink()
        self.invoke('recover', '--list', status=1)
        os.mkfifo(draft, mode=0o600)
        self.invoke('recover', DAY, status=1)
        self.assertTrue(draft.is_fifo())

    def test_private_and_legacy_guards(self):
        self.fixture()
        for parent in [self.store, self.pages]:
            marker = parent / 'privacy.json'
            marker.symlink_to('absent')
            self.invoke('recover', '--list', status=1)
            self.invoke('recover', DAY, status=1)
            marker.unlink()
        self.page.unlink()
        self.page.with_suffix('.json').touch()
        self.invoke('recover', DAY, status=1)
        del self.env['SP_PAGES']
        self.fixture(root=self.store / 'pages', current=None)
        (self.store / f'{DAY}.json').touch()
        self.invoke('recover', DAY, status=1)

    def test_incomplete_or_hostile_entry_cannot_hide_or_select_another(self):
        good = self.fixture()
        bad = self.fixture()
        (bad / 'target').unlink()
        listing = self.invoke('recover', '--list', status=1)
        self.assertIn(good.name[11:].encode(), listing.stdout)
        self.assertNotIn(bad.name[11:].encode(), listing.stdout)
        self.invoke('recover', DAY, status=1)
        self.invoke('recover', DAY, good.name[11:])
        (bad / 'target').write_bytes(b'/no/such/path/../unrelated')
        (bad / 'target').chmod(0o600)
        self.invoke('recover', DAY, bad.name[11:], status=1)
        bad.rename(self.drafts / 'bad\x1b[31m')
        listing = self.invoke('recover', '--list', status=1)
        self.assertNotIn(b'\x1b', listing.stdout + listing.stderr)

    def test_binary_and_oversized_refused_without_partial_diffs(self):
        folder = self.fixture()
        for bad in [b'\x00', b'\xff']:
            (folder / self.page.name).write_bytes(NEW + bad)
            self.invoke('recover', '--list')
            p = self.invoke('recover', DAY, status=1)
            self.assertIn(b'binary', p.stderr)
            self.assertNotIn(b'@@', p.stdout)
        with (folder / self.page.name).open('wb') as file:
            file.truncate(16 * 1024 * 1024 + 1)
        self.invoke('recover', DAY, status=1)
        self.assertEqual(list(self.store.iterdir()), [self.drafts])


if __name__ == '__main__':
    unittest.main()

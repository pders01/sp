"""Exercise the shared external editor lifecycle in synthetic homes only."""

import json
import os
from pathlib import Path
import select
import stat
import subprocess
import sys
import tempfile
import unittest


if len(sys.argv) < 2:
    raise SystemExit(f'usage: {sys.argv[0]} PATH_TO_SP [unittest options]')
SP = Path(sys.argv.pop(1)).resolve(strict=True)
DAY = '2024-02-29'
OLD = b'baseline-private\x00\xff\r\n'
NEW = b'candidate-private\x00\xff\r\n'


class Edit(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve()
        self.pages = self.home / 'custom records'
        self.pages.mkdir(mode=0o700)
        self.page = self.pages / f'{DAY}.md'
        self.drafts = self.home / '.sp' / 'drafts'
        self.editor = self.home / 'editor with spaces'
        self.log = self.home / 'draft log'
        self.env = dict(HOME=str(self.home), SP_PAGES=str(self.pages), PATH=str(self.home),
                        EDITOR=str(self.editor), LOG=str(self.log), LIVE=str(self.page))

    def script(self, action):
        self.editor.write_text(f'#!{sys.executable}\n' + '''
import json, os, sys
from pathlib import Path
assert len(sys.argv) == 2
file = Path(sys.argv[1])
live = Path(os.environ['LIVE'])
assert file != live and file.name == live.name
assert file.parent.parent == Path(os.environ['HOME']) / '.sp' / 'drafts'
assert (file.parent.stat().st_mode & 0o777) == 0o700
assert (file.parent / 'target').read_text() == str(live)
for item in file.parent.iterdir():
    assert (item.stat().st_mode & 0o777) == 0o600
Path(os.environ['LOG']).write_text(json.dumps(str(file)))
''' + f'old = {OLD!r}\nnew = {NEW!r}\n' + action + '\n')
        self.editor.chmod(0o700)

    def edit(self, action, status=0):
        self.script(action)
        self.log.unlink(missing_ok=True)
        p = subprocess.run([SP, 'edit', DAY], env=self.env, cwd=self.home, timeout=5,
                           stdin=subprocess.DEVNULL, capture_output=True)
        self.assertEqual(p.returncode, status, p.stderr)
        self.assertFalse(p.stdout)
        for secret in [b'baseline-private', b'candidate-private', b'external-private']:
            self.assertNotIn(secret, p.stderr)
        return p.stderr

    def draft(self):
        return Path(json.loads(self.log.read_text()))

    def test_existing_binary_atomic_save_and_private_cleanup(self):
        self.page.write_bytes(OLD)
        self.edit('''assert file.read_bytes() == old
assert (file.parent / 'base.md').read_bytes() == old
tmp = file.with_suffix('.tmp')
tmp.write_bytes(new)
tmp.replace(file)''')
        self.assertEqual(self.page.read_bytes(), NEW)
        self.assertEqual(stat.S_IMODE(self.page.stat().st_mode), 0o600)
        self.assertEqual(list(self.drafts.iterdir()), [])

    def test_default_missing_cancel_vs_explicit_empty(self):
        del self.env['SP_PAGES']
        self.page = self.home / '.sp' / 'pages' / f'{DAY}.md'
        self.env['LIVE'] = str(self.page)
        check = "assert not file.exists() and (file.parent / 'base.absent').is_file()\n"
        self.edit(check)
        self.assertFalse(self.page.parent.exists())
        self.edit(check + "file.touch()")
        self.assertEqual(self.page.read_bytes(), b'')
        self.assertEqual(list(self.drafts.iterdir()), [])

    def test_unchanged_draft_does_not_restore_live(self):
        self.page.write_bytes(OLD)
        before = self.page.stat()
        self.edit('file.write_bytes(old)')
        self.assertEqual(self.page.stat().st_ino, before.st_ino)
        self.assertEqual(self.page.stat().st_mtime_ns, before.st_mtime_ns)
        self.edit('live.unlink()')
        self.assertFalse(self.page.exists())
        self.assertFalse((self.pages / f'.{DAY}.md.lock').exists())
        self.assertFalse(list(self.drafts.iterdir()))

    def test_missing_empty_and_deleted_conflicts(self):
        for initial in [None, b'', OLD]:
            if initial is None:
                self.page.unlink(missing_ok=True)
                mutation = 'live.touch()'
            else:
                self.page.write_bytes(initial)
                mutation = 'live.unlink()'
            error = self.edit('file.write_bytes(new)\n' + mutation, 3)
            draft = self.draft()
            base = draft.parent / ('base.absent' if initial is None else 'base.md')
            self.assertEqual(base.read_bytes(), initial or b'')
            self.assertEqual(draft.read_bytes(), NEW)
            self.assertIn(b'conflict', error)
            for path in [base, draft, self.page]:
                self.assertIn(os.fsencode(path), error)
            if initial is None:
                self.assertEqual(self.page.read_bytes(), b'')
            else:
                self.assertFalse(self.page.exists())
        self.assertEqual(len(list(self.drafts.iterdir())), 3)

    def test_concurrent_editors_then_manual_resolution(self):
        self.page.write_bytes(OLD)
        self.script('''assert file.read_bytes() == old
print(file, flush=True)
file.write_bytes(sys.stdin.buffer.readline())''')
        def start():
            p = subprocess.Popen([SP, DAY], env=self.env, cwd=self.home, stdin=subprocess.PIPE,
                                 stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            self.addCleanup(p.wait)
            self.addCleanup(p.kill)
            self.assertTrue(select.select([p.stdout], [], [], 5)[0], 'editor blocked on lock')
            path = Path(p.stdout.readline().decode().strip())
            self.assertTrue(path.is_file())
            return p, path
        a, first = start()
        b, second = start()
        self.assertNotEqual(first.parent, second.parent)
        a.communicate(b'first\n', timeout=5)
        self.assertEqual(a.returncode, 0)
        self.assertFalse(first.parent.exists())
        _, err = b.communicate(b'second\n', timeout=5)
        self.assertEqual(b.returncode, 3, err)
        self.assertEqual(second.read_bytes(), b'second\n')
        self.assertEqual(self.page.read_bytes(), b'first\n')
        self.edit("assert file.read_bytes() == b'first\\n'\nfile.write_bytes(b'first\\nsecond\\n')")
        self.assertEqual(self.page.read_bytes(), b'first\nsecond\n')
        self.assertEqual(second.read_bytes(), b'second\n')
        self.assertEqual((second.parent / 'base.md').read_bytes(), OLD)

    def test_editor_failure_and_save_refusal_keep_changed_work(self):
        self.page.write_bytes(OLD)
        error = self.edit("tmp = file.with_suffix('.tmp')\ntmp.write_bytes(new)\ntmp.chmod(0o644)\ntmp.replace(file)\nsys.exit(23)", 23)
        self.assertIn(b'editor exited 23', error)
        draft = self.draft()
        self.assertIn(os.fsencode(draft), error)
        self.assertEqual(stat.S_IMODE(draft.stat().st_mode), 0o600)
        self.assertEqual(draft.read_bytes(), NEW)
        self.assertEqual(self.page.read_bytes(), OLD)
        error = self.edit("file.write_bytes(new)\n(live.parent / 'privacy.json').touch()", 1)
        self.assertIn(os.fsencode(self.draft()), error)
        self.assertEqual(self.draft().read_bytes(), NEW)
        self.assertEqual(self.page.read_bytes(), OLD)
        self.assertEqual(len(list(self.drafts.iterdir())), 2)

    def test_extra_editor_files_retained_with_clear_status(self):
        self.page.write_bytes(OLD)
        for action, expected in [('file.write_bytes(new)', b'page saved'), ('', b'draft unchanged')]:
            error = self.edit("file.with_suffix('.bak').write_bytes(old)\n" + action, 4)
            self.assertIn(expected, error)
            self.assertEqual(self.draft().with_suffix('.bak').read_bytes(), OLD)
            self.assertEqual(self.page.read_bytes(), NEW)

    def test_unsafe_editor_output_never_follows_or_removes_it(self):
        self.page.write_bytes(OLD)
        for action in ['file.symlink_to(live)', 'os.link(live, file)', 'os.mkfifo(file)',
                       'file.mkdir()', 'file.with_name("base.md").unlink()']:
            self.edit('file.unlink()\n' + action, 1)
            self.assertEqual(self.page.read_bytes(), OLD)
            if action.startswith('os.link'):
                self.assertEqual(self.page.stat().st_nlink, 2)
                self.draft().unlink()
            elif action.startswith('file.symlink'):
                self.assertTrue(self.draft().is_symlink())
        self.edit('file.unlink()', 1)
        self.assertEqual(self.page.read_bytes(), OLD)

    def test_swapped_bundle_is_not_followed_or_cleaned(self):
        self.page.write_bytes(OLD)
        self.edit("""file.write_bytes(new)
moved = file.parent.with_suffix('.moved')
file.parent.rename(moved)
file.parent.symlink_to(moved)
""", 1)
        self.assertTrue(self.draft().parent.is_symlink())
        self.assertEqual(self.page.read_bytes(), OLD)
        moved = self.draft().parent.with_suffix('.moved')
        self.assertEqual((moved / self.page.name).read_bytes(), NEW)
        self.assertEqual((moved / 'base.md').read_bytes(), OLD)

    def test_unsafe_draft_location_or_privacy_marker_stops_before_launch(self):
        self.page.write_bytes(OLD)
        store = self.home / '.sp'
        store.mkdir(mode=0o700)
        self.drafts.symlink_to(self.pages)
        self.edit('sys.exit(24)', 1)
        self.assertFalse(self.log.exists())
        self.drafts.unlink()
        marker = store / 'privacy.json'
        marker.touch()
        self.edit('sys.exit(24)', 1)
        self.assertFalse(self.log.exists())
        marker.unlink()
        for overlap in [self.home, store, self.drafts, self.drafts / 'inside']:
            self.env['SP_PAGES'] = str(overlap)
            self.edit('sys.exit(24)', 1)
            self.assertFalse(self.log.exists())
        self.assertFalse(self.drafts.exists())
        self.assertEqual(self.page.read_bytes(), OLD)


if __name__ == '__main__':
    unittest.main()

"""Synthetic offline migration checks. Run: python3 -B scripts/test_migrate_pages.py"""

from contextlib import redirect_stderr, redirect_stdout
import io
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import migrate_pages as migration


DAY = '2024-02-29'
NEXT = '2024-03-01'
TEXT = 'secret note 🪴\r\n\r\nno trailing newline'
STAMP = '2024-02-29T23:59:59.123456789-03:30'


class Migration(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve()
        self.src = self.home / '.sp'
        self.src.mkdir(mode=0o700)
        self.dst = self.src / 'pages'
        self.source = self.src / f'{DAY}.json'
        self.target = self.dst / f'{DAY}.md'

    def page(self, date=DAY, **fields):
        data = dict(version=3, date=date, content=TEXT)
        data.update(fields)
        (self.src / f'{date}.json').write_text(json.dumps(data), encoding='utf-8')

    def cli(self, *args, status=0, paths=None):
        env = dict(HOME=str(self.home), SP_PAGES=str(self.home / 'wrong'))
        cmd = [sys.executable, '-B', migration.__file__, *(paths if paths is not None else (self.src, self.dst)), *args]
        result = subprocess.run(cmd, env=env, capture_output=True, timeout=5)
        output = result.stdout + result.stderr
        self.assertEqual(result.returncode, status, output)
        self.assertNotIn(b'secret', output)
        self.assertNotIn(b'Traceback', output)
        self.assertFalse((self.home / 'wrong').exists())
        return output

    def failed_write(self):
        out = io.StringIO()
        with redirect_stdout(out), redirect_stderr(out):
            self.assertEqual(migration.migrate(self.src, self.dst, True), 1)
        self.assertNotIn('secret', out.getvalue())
        self.assertFalse(list(self.dst.glob('*.tmp')))
        return out.getvalue()

    def test_explicit_dry_run_and_exact_idempotent_copy(self):
        record = dict(id='one', date=DAY, source='agent', section='Work',
                      bullets=['deleted secret history'], created=STAMP)
        self.page(created=STAMP, modified='0001-01-01T00:00:00Z', applied_templates=['one'], contributions=[record])
        self.page('0000-02-29', content='')
        self.page('9999-12-31', content='\x00\n')
        (self.src / 'config.toml').write_text('unused')
        index = self.src / ('.sp-buffer-recovery-' + 'a' * 64 + '.json')
        index.write_text('secret reference, not a page')
        def snapshot(folder):
            return {p.name: (p.stat().st_ino, p.stat().st_mode, p.stat().st_mtime_ns, p.read_bytes())
                    for p in folder.iterdir() if p.is_file()}
        before = snapshot(self.src)
        for flags in [(), ('--dry-run',)]:
            self.assertIn(b'create=3', self.cli(*flags))
            self.assertFalse(self.dst.exists())
        self.assertIn(b'published=3', self.cli('--write'))
        self.assertEqual(self.target.read_bytes(), TEXT.encode())
        self.assertEqual((self.dst / '0000-02-29.md').read_bytes(), b'')
        self.assertEqual((self.dst / '9999-12-31.md').read_bytes(), b'\x00\n')
        self.assertEqual(stat.S_IMODE(self.dst.stat().st_mode), 0o700)
        for file in self.dst.iterdir():
            self.assertEqual(stat.S_IMODE(file.stat().st_mode), 0o600)
        after = snapshot(self.dst)
        self.assertIn(b'unchanged=3', self.cli('--write'))
        self.assertEqual(snapshot(self.dst), after)
        self.assertEqual(snapshot(self.src), before)

    def test_no_defaults_no_abbreviation_no_same_store(self):
        self.cli(status=2, paths=())
        self.cli('--write', '--dry-run', status=2)
        self.cli('--w', status=2)
        self.cli('--write', paths=(self.src, self.src), status=1)
        self.cli('--write', paths=(self.src, self.home / 'absent' / 'dest'), status=1)
        self.assertFalse(self.dst.exists())

    def test_bad_json_formats_block_entire_batch(self):
        self.page(NEXT)
        valid = dict(version=3, date=DAY, content=TEXT)
        bad = [b'[]', b'\xff', b'{}{}', b'{"version":3,"version":3}', b'{"secret":NaN}',
               b'{"date":"2024-02-29","content":"\\ud800","version":3}',
               b'{"version":3,"date":"2024-02-29","content":"","contributions":[{"id":"a","id":"b"}]}']
        for change in [dict(version=n) for n in [0, 1, 2, 4, True, 3.0, '3']] + [
                dict(content=None), dict(date=NEXT), dict(private=False), dict(encrypted=False),
                dict(agent={}), dict(unknown=0), dict(Content='alias'), dict(applied_templates=[1]),
                dict(contributions=[{}]), dict(created='not a date'), dict(modified=None),
                dict(applied_templates=['\ud800'])]:
            bad.append(json.dumps(dict(valid, **change)).encode())
        for raw in bad:
            self.source.write_bytes(raw)
            self.assertIn(b'blocked=1', self.cli('--write', status=1))
            self.assertFalse(self.dst.exists())
        with self.source.open('wb') as f:
            f.truncate(migration.LIMIT + 1)
        self.assertIn(b'16 MiB', self.cli(status=1))

    def test_noncanonical_names_and_privacy_markers(self):
        self.page()
        for name in ['2023-02-29.json', '2024-2-29.json', '0000-13-01.json', 'secret\x1b.json', 'x.JSON']:
            extra = self.src / name
            extra.touch()
            self.assertNotIn(b'\x1b', self.cli('--write', status=1))
            extra.unlink()
        self.dst.mkdir()
        for folder in (self.src, self.dst):
            marker = folder / 'privacy.json'
            marker.write_text('{"state":"disabled"}')
            self.cli(status=1)
            marker.unlink()
            marker.symlink_to('absent')
            self.cli('--write', status=1)
            marker.unlink()
        self.assertFalse(self.target.exists())

    def test_json_shadow_or_different_markdown_stops_every_write(self):
        self.page()
        self.page(NEXT)
        self.dst.mkdir()
        shadow = self.dst / self.source.name
        shadow.symlink_to('absent')
        self.cli('--write', status=1)
        shadow.unlink()
        self.target.write_bytes(b'other secret')
        self.assertIn(b'conflict', self.cli('--write', status=1))
        self.assertEqual(self.target.read_bytes(), b'other secret')
        self.assertFalse((self.dst / f'{NEXT}.md').exists())

    def test_unsafe_directories_and_files(self):
        self.page()
        self.dst.mkdir()
        self.target.write_bytes(TEXT.encode())
        for path in [self.target, self.dst, self.source, self.src]:
            mode = path.stat().st_mode & 0o777
            path.chmod(mode | 0o020)
            self.cli('--write', status=1)
            path.chmod(mode)
            moved = self.home / 'moved'
            path.rename(moved)
            path.symlink_to(moved)
            self.cli('--write', status=1)
            path.unlink()
            moved.rename(path)
        for path in [self.target, self.source]:
            link = self.home / 'alias'
            os.link(path, link)
            self.cli('--write', status=1)
            link.unlink()
            path.rename(link)
            os.mkfifo(path)
            self.cli('--write', status=1)
            path.unlink()
            link.rename(path)

    def test_change_during_staging_and_collision_at_publication(self):
        self.page()
        original_sync = os.fsync
        self.dst.mkdir()
        def changed(fd):
            original_sync(fd)
            self.page(content='late secret')
        with patch.object(os, 'fsync', changed):
            self.assertIn('published=0', self.failed_write())
        self.assertFalse(self.target.exists())
        link = os.link
        def collision(*args, **kwargs):
            self.target.write_bytes(b'external')
            link(*args, **kwargs)
        with patch.object(os, 'link', collision):
            self.assertIn('published=0', self.failed_write())
        self.assertEqual(self.target.read_bytes(), b'external')

    def test_late_marker_or_staging_failure_leaves_no_page(self):
        self.page()
        self.dst.mkdir()
        with patch.object(os, 'fsync', side_effect=OSError('secret')):
            self.assertIn('published=0', self.failed_write())
        self.assertFalse(self.target.exists())
        marker = self.src / 'privacy.json'
        with patch.object(os, 'fsync', side_effect=lambda fd: marker.touch()):
            self.assertIn('privacy marker', self.failed_write())
        self.assertFalse(self.target.exists())

    def test_substituted_stage_is_never_published_or_removed(self):
        self.page()
        self.dst.mkdir()
        def substitute(fd):
            stage, = self.dst.glob('.sp-import-*.tmp')
            stage.unlink()
            stage.symlink_to(self.source)
        with patch.object(os, 'fsync', substitute), patch.object(os, 'link') as link:
            with redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
                self.assertEqual(migration.migrate(self.src, self.dst, True), 1)
            link.assert_not_called()
        self.assertFalse(os.path.lexists(self.target))
        stage, = self.dst.glob('.sp-import-*.tmp')
        self.assertTrue(stage.is_symlink())

    def test_unsafe_default_parent_even_when_pages_already_exists(self):
        self.page()
        parent = self.home / 'copy' / '.sp'
        parent.mkdir(parents=True)
        parent.chmod(0o777)
        paths = (self.src, parent / 'pages')
        self.cli('--write', paths=paths, status=1)
        paths[1].mkdir(mode=0o700)
        self.cli('--write', paths=paths, status=1)
        self.assertFalse(list(paths[1].iterdir()))

    def test_mixed_case_pages_still_checks_parent(self):
        self.page()
        parent = self.home / 'copy' / '.SP'
        parent.mkdir(mode=0o700, parents=True)
        dest = parent / 'Pages'
        paths = (self.src, dest)
        marker = parent / 'privacy.json'
        marker.symlink_to('absent')
        self.assertIn(b'privacy marker', self.cli(paths=paths, status=1))
        marker.unlink()
        (parent / self.source.name).touch()
        self.assertIn(b'parent JSON', self.cli('--write', paths=paths, status=1))
        self.assertFalse(dest.exists())
        (parent / self.source.name).unlink()
        dest.mkdir(mode=0o700)
        parent.chmod(0o777)
        self.cli('--write', paths=paths, status=1)
        self.assertFalse(list(dest.iterdir()))

    def test_partial_flush_failure_preserves_visible_file_and_reruns(self):
        self.page()
        self.page(NEXT)
        self.dst.mkdir()
        sync = os.fsync
        def fail_directory(fd):
            if stat.S_ISDIR(os.fstat(fd).st_mode):
                raise OSError('secret')
            sync(fd)
        with patch.object(os, 'fsync', fail_directory):
            self.assertIn('published=1', self.failed_write())
        self.assertEqual(self.target.read_bytes(), TEXT.encode())
        inode = self.target.stat().st_ino
        self.assertIn(b'published=1 unchanged=1', self.cli('--write'))
        self.assertEqual(self.target.stat().st_ino, inode)


if __name__ == '__main__':
    unittest.main()

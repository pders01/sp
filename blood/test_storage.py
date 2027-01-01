"""Run from blood/ with the pinned Blood on PATH. Only disposable synthetic data."""

import fcntl
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest


DAY = '2024-02-29'


def build(output):
    with tempfile.TemporaryDirectory() as work:
        source = Path(work) / 'src'
        source.mkdir()
        for name in ['package.blood', 'storage.blood']:
            shutil.copyfile(name, source / name)
        shutil.copyfile('tests/save.blood.in', source / 'main.blood')
        env = dict(os.environ, HOME=work, XDG_CONFIG_HOME=work, TMPDIR=work,
                   BLOOD_DB=str(Path(work) / 'store'), BLOOD_OFFLINE='1')
        subprocess.run(['blood', 'build', '--release', '-o', output.resolve()],
                       cwd=source, env=env, check=True)


class Storage(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve()
        self.pages = self.home / 'my pages'
        self.page = self.pages / f'{DAY}.md'
        self.lock = self.pages / f'.{DAY}.md.lock'
        self.env = dict(HOME=str(self.home), SP_PAGES=str(self.pages))
        self.old = self.home / 'baseline'
        self.new = self.home / 'candidate'
        self.old.write_bytes(b'old')
        self.new.write_bytes(b'new')

    def save(self, baseline='-', status=0, day=DAY):
        result = subprocess.run([DRIVER, day, baseline, self.new], env=self.env,
                                timeout=5, input=b'', capture_output=True)
        self.assertEqual(result.returncode, status, result.stderr)
        return result.stdout.strip()

    def test_stale_revision_at_publication(self):
        self.pages.mkdir()
        original = self.pages / 'original'
        original.write_bytes(b'old')
        target = self.pages / 'test-target'
        self.env['SP_TEST_FAULT'] = 'stale'
        # Missing after compare, replaced at equal size/mtime, or a link
        # back to the original inode: no rename and no leaked stage.
        self.assertEqual(self.save(status=3), b'conflict')
        self.assertEqual(list(self.pages.iterdir()), [original])
        target.write_bytes(b'new')
        stamp = original.stat().st_mtime_ns
        os.utime(target, ns=(stamp, stamp))
        self.assertEqual(self.save(status=3), b'conflict')
        self.assertEqual(target.read_bytes(), b'new')
        target.unlink()
        target.symlink_to(original)
        self.assertEqual(self.save(status=3), b'conflict')
        self.assertTrue(target.is_symlink())
        self.assertEqual(original.read_bytes(), b'old')
        self.assertEqual(set(self.pages.iterdir()), {original, target})

    def test_publication_boundaries(self):
        self.pages.mkdir()
        target = self.pages / 'test-target'
        target.write_bytes(b'competitor')
        self.env['SP_TEST_FAULT'] = 'link'
        self.assertEqual(self.save(status=3), b'conflict')
        self.assertEqual(target.read_bytes(), b'competitor')
        self.assertEqual(list(self.pages.iterdir()), [target])
        target.unlink()
        target.mkdir()
        self.env['SP_TEST_FAULT'] = 'rename'
        self.save(status=1)
        self.assertTrue(target.is_dir())
        self.assertEqual(list(self.pages.iterdir()), [target])
        target.rmdir()
        self.env['SP_TEST_FAULT'] = 'sync'
        self.assertEqual(self.save(status=4), b'published: sync failed')
        self.assertEqual(target.read_bytes(), b'test content')
        self.env['SP_TEST_FAULT'] = 'cleanup'
        self.assertEqual(self.save(status=4), b'published: cleanup failed')
        self.assertEqual(target.read_bytes(), b'test content')

    def test_default_store_and_aliases(self):
        store = self.home / '.sp'
        store.mkdir(mode=0o700)
        for marker in ['privacy.json', f'{DAY}.json']:
            path = store / marker
            path.write_bytes(b'legacy')
            for suffix in ['', '/', '/.', '//']:
                self.env['HOME'] = str(self.home) + suffix
                for custom in [None, str(store / 'pages') + '/.']:
                    if custom is None:
                        self.env.pop('SP_PAGES', None)
                    else:
                        self.env['SP_PAGES'] = custom
                    self.save(status=1)
                    self.assertEqual(list(store.iterdir()), [path])
                    self.assertEqual(path.read_bytes(), b'legacy')
            path.unlink()
        store.rmdir()
        del self.env['SP_PAGES']
        self.assertEqual(self.save(), b'saved')
        self.assertEqual((store / 'pages' / self.page.name).read_bytes(), b'new')
        for folder in [store, store / 'pages']:
            self.assertEqual(stat.S_IMODE(folder.stat().st_mode), 0o700)

    def test_missing_empty_and_disappeared_are_distinct(self):
        self.assertEqual(self.save(self.old, status=3), b'conflict')
        self.assertFalse(self.pages.exists())
        self.new.write_bytes(b'')
        self.assertEqual(self.save(), b'saved')
        self.assertEqual(self.save(self.new), b'unchanged')
        self.assertEqual(self.save(status=3), b'conflict')
        self.page.unlink()
        self.assertEqual(self.save(self.new, status=3), b'conflict')
        self.assertFalse(self.page.exists())

    def test_compare_content_not_stats(self):
        self.pages.mkdir()
        self.page.write_bytes(b'old')
        before = self.page.stat()
        self.page.write_bytes(b'OLD')
        os.utime(self.page, ns=(before.st_atime_ns, before.st_mtime_ns))
        self.assertEqual(self.save(self.old, status=3), b'conflict')
        self.assertEqual(self.page.read_bytes(), b'OLD')
        # Even an unchanged proposal cannot silently succeed on a stale base.
        self.new.write_bytes(b'old')
        self.assertEqual(self.save(self.old, status=3), b'conflict')
        replacement = self.home / 'replacement'
        replacement.write_bytes(b'old')
        replacement.replace(self.page)
        self.new.write_bytes(b'updated')
        self.assertEqual(self.save(self.old), b'saved')
        self.assertEqual(self.page.read_bytes(), b'updated')
        self.assertEqual(stat.S_IMODE(self.page.stat().st_mode), 0o600)

    def test_root_modes_and_bad_dates(self):
        for day in ['../bad', '2023-02-29', '2024-2-29', 'today', '2024-02-29/extra']:
            self.save(status=1, day=day)
        self.assertFalse(self.pages.exists())
        self.pages.mkdir()
        for mode in [0o777, 0o775, 0o757]:
            self.pages.chmod(mode)
            self.save(status=1)
            self.assertEqual(list(self.pages.iterdir()), [])
        self.pages.chmod(0o755)
        self.assertEqual(self.save(), b'saved')
        self.assertEqual(stat.S_IMODE(self.pages.stat().st_mode), 0o755)

    def test_linked_and_invalid_roots(self):
        other = self.home / 'outside'
        other.mkdir()
        self.pages.symlink_to(other)
        for suffix in ['', '/', '/.', '//']:
            self.env['SP_PAGES'] = str(self.pages) + suffix
            self.save(status=1)
        self.pages.unlink()
        self.pages.touch()
        for root in [str(self.pages), 'relative', str(other / '..' / 'test')]:
            self.env['SP_PAGES'] = root
            self.save(status=1)
        del self.env['SP_PAGES']
        (self.home / '.sp').symlink_to(other)
        self.save(status=1)
        self.assertEqual(list(other.iterdir()), [])

    def test_unsafe_targets_and_lock_sentinels(self):
        self.pages.mkdir()
        for path in [self.page, self.lock]:
            path.symlink_to(self.old)
            self.save(self.old, status=1)
            self.assertTrue(path.is_symlink())
            path.unlink()
            path.symlink_to(self.home / 'dangling')
            self.save(status=1)
            self.assertTrue(path.is_symlink())
            path.unlink()
            os.mkfifo(path)
            self.save(status=1)
            path.unlink()
            path.mkdir()
            self.save(status=1)
            path.rmdir()
            os.link(self.old, path)
            self.save(self.old, status=1)
            path.unlink()
            self.assertEqual(self.old.read_bytes(), b'old')
            self.assertFalse((self.home / 'dangling').exists())
            self.lock.unlink(missing_ok=True)

    def test_custom_privacy_and_json_guards(self):
        self.pages.mkdir()
        legacy = self.pages / f'{DAY}.json'
        legacy.write_text('leave intact')
        self.save(status=1)
        self.assertFalse(self.page.exists())
        self.page.write_bytes(b'old')
        marker = self.pages / 'privacy.json'
        marker.write_bytes(b'{"version":2,"state":"disabled"}')
        self.save(self.old, status=1)
        self.assertEqual(self.page.read_bytes(), b'old')
        marker.unlink()
        marker.symlink_to(self.home / 'absent')
        self.save(self.old, status=1)
        marker.unlink()
        # A custom directory is isolated from HOME/.sp; existing Markdown
        # can coexist with a JSON backup, but must never overwrite it.
        (self.home / '.sp').mkdir()
        (self.home / '.sp' / 'privacy.json').touch()
        self.assertEqual(self.save(self.old), b'saved')
        self.assertEqual(legacy.read_text(), 'leave intact')

    def test_waits_per_date_and_rechecks_after_lock(self):
        self.pages.mkdir()
        self.page.write_bytes(b'old')
        with self.lock.open('wb') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            child = subprocess.Popen([DRIVER, DAY, self.old, self.new], env=self.env,
                                     stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            try:
                with self.assertRaises(subprocess.TimeoutExpired):
                    child.wait(.15)
                self.assertEqual(self.save(day='2024-02-28'), b'saved')
                self.page.write_bytes(b'new')
                fcntl.flock(lock, fcntl.LOCK_UN)
                out, err = child.communicate(timeout=5)
                self.assertEqual((child.returncode, out), (3, b'conflict\n'), err)
            finally:
                child.kill()
                child.wait()
        self.assertEqual(self.page.read_bytes(), b'new')

    def test_racing_creators_and_replacers(self):
        candidates = [self.home / f'candidate-{n}' for n in range(6)]
        for i, file in enumerate(candidates):
            file.write_bytes(bytes([65 + i]) * 32768)
        for baseline in ['-', self.old]:
            if baseline != '-':
                self.page.write_bytes(b'old')
            children = [subprocess.Popen([DRIVER, DAY, baseline, file], env=self.env,
                                         stdout=subprocess.PIPE, stderr=subprocess.PIPE)
                        for file in candidates]
            try:
                statuses = []
                for process in children:
                    out, err = process.communicate(timeout=8)
                    self.assertIn(process.returncode, (0, 3), (out, err))
                    statuses.append(process.returncode)
                self.assertEqual(statuses.count(0), 1)
                self.assertEqual(self.page.read_bytes(), candidates[statuses.index(0)].read_bytes())
                self.assertEqual(set(self.pages.iterdir()), {self.page, self.lock})
            finally:
                for process in children:
                    process.kill()
                    process.wait()

    def test_create_replace_noop(self):
        self.assertEqual(self.save(), b'saved')
        self.assertEqual(self.page.read_bytes(), b'new')
        for path, mode in [(self.pages, 0o700), (self.page, 0o600), (self.lock, 0o600)]:
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), mode)
        before = self.page.stat()
        self.assertEqual(self.save(self.new), b'unchanged')
        self.assertEqual(self.page.stat().st_ino, before.st_ino)
        self.assertEqual(self.page.stat().st_mtime_ns, before.st_mtime_ns)
        self.assertEqual(self.save(status=3), b'conflict')
        self.assertEqual(self.save(self.old, status=3), b'conflict')
        self.old.write_bytes(b'new')
        self.new.write_bytes(b'\x00\xff\r\n')
        self.assertEqual(self.save(self.old), b'saved')
        self.assertEqual(self.page.read_bytes(), self.new.read_bytes())
        self.assertEqual(set(self.pages.iterdir()), {self.page, self.lock})


if __name__ == '__main__':
    if len(sys.argv) == 3 and sys.argv[1] == '--build':
        build(Path(sys.argv[2]))
    else:
        with tempfile.TemporaryDirectory() as work:
            DRIVER = Path(work) / 'driver'
            build(DRIVER)
            unittest.main()

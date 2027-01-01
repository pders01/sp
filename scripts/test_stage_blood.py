"""Offline stager tests. Add --candidate DIR to exercise a real staged pair."""

import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import stage_blood as stage


CANDIDATE = None
if __name__ == '__main__' and sys.argv[1:2] == ['--candidate']:
    CANDIDATE = Path(sys.argv[2]).absolute()
    del sys.argv[1:3]


def executable(path, body):
    path.write_text(f'#!{sys.executable}\n' + body)
    path.chmod(0o700)


class Stage(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.work = Path(temp.name).resolve()
        self.pair = self.work / 'pair with spaces'
        self.sp = self.work / 'input sp'
        self.mdv = self.work / 'input mdv'
        old = self.work / 'existing'
        old.mkdir()
        for name in ('sp', 'mdv'):
            executable(old / name, f'print("previous {name}")')
        self.env = dict(HOME=str(self.work), SP_PAGES=str(self.work / 'unused'),
                        PATH=f'{old}:/usr/bin:/bin', EDITOR='not-for-probes', SP_THEME='invalid')
        executable(self.sp, '''
import json, os, shutil, sys
if sys.argv[1:] == ['--version']:
    assert 'EDITOR' not in os.environ and 'SP_THEME' not in os.environ
    assert os.path.samefile(os.environ['HOME'], '.')
    print('sp (Blood 0.0.28, unreleased candidate)')
else:
    print(json.dumps([shutil.which('sp'), shutil.which('mdv'), *sys.argv[1:]]))
''')
        executable(self.mdv, r'''
import os, sys
assert 'EDITOR' not in os.environ and os.environ['PATH'] == '/usr/bin:/bin'
assert os.path.samefile(os.environ['HOME'], '.')
assert sys.argv[1:7] == ['--stdout', '--layout', 'terminal', '--width', '24', '--color']
assert sys.argv[-1] == '-' and '**small**' in sys.stdin.read()
print('\x1b[1mSPRING\x1b[0m' if sys.argv[-2] == 'always' else 'SPRING')
print('A small sample page with\nenough words to wrap.')
''')

    def run_tool(self, *args, status=0):
        p = subprocess.run(args, cwd=self.work, env=self.env, capture_output=True, timeout=10)
        self.assertEqual(p.returncode, status, p.stderr)
        return p.stdout

    def stage(self, status=0):
        return self.run_tool(sys.executable, '-B', stage.__file__, '--sp', self.sp,
                             '--mdv', self.mdv, self.pair, status=status)

    def test_move_with_spaces_argv_and_scoped_renderer(self):
        self.stage()
        dest = self.work / 'moved pair $(false)'
        self.pair.rename(dest)
        self.assertEqual([p.name for p in (dest / 'bin').iterdir()], ['sp-blood'])
        self.assertEqual((dest / 'libexec/sp').read_bytes(), self.sp.read_bytes())
        self.assertEqual((dest / 'libexec/renderer/mdv').read_bytes(), self.mdv.read_bytes())
        self.assertEqual(stat.S_IMODE(dest.stat().st_mode), 0o700)
        self.assertFalse((self.work / 'unused').exists())
        self.assertEqual((dest / 'migrate_pages.py').read_bytes(), (stage.ROOT / 'scripts/migrate_pages.py').read_bytes())
        self.assertTrue((dest / 'blood-transition.md').is_file())
        args = ['--', 'a b', '$(touch unexpected)', '']
        paths = json.loads(self.run_tool(dest / 'bin/sp-blood', *args))
        self.assertEqual(paths, [str(self.work / 'existing/sp'), str(dest / 'libexec/renderer/mdv'), *args])
        self.assertEqual(self.run_tool('sp'), b'previous sp\n')
        self.assertEqual(self.run_tool('mdv'), b'previous mdv\n')
        self.assertFalse((self.work / 'unexpected').exists())

    def test_wrong_sp_and_renderers_fail_before_publication(self):
        for body in ['print("mdv 0.32.11")', 'import sys; print(sys.stdin.read())',
                     'raise SystemExit(2)', 'print("SPRING A small sample page with enough words to wrap.")',
                     r'print("SPRING\nA small sample page with\nenough words to wrap.")',
                     r'print("\x1b[2JSPRING\nA small sample page with\nenough words to wrap.")']:
            executable(self.mdv, body)
            self.stage(1)
            self.assertFalse(self.pair.exists())
        executable(self.sp, 'print("sp version sp v0.27.0")')
        self.stage(1)
        self.assertFalse(self.pair.exists())

    def test_no_fallback_to_system_mdv_or_indirect_launcher(self):
        self.stage()
        launcher = self.pair / 'bin/sp-blood'
        alias = self.work / 'alias'
        alias.symlink_to(launcher)
        self.run_tool(alias, status=1)
        renderer = self.pair / 'libexec/renderer/mdv'
        renderer.unlink()
        self.run_tool(launcher, status=1)
        renderer.symlink_to(self.work / 'existing/mdv')
        self.run_tool(launcher, status=1)

    def test_colon_rejected_during_stage_and_after_move(self):
        self.stage()
        bad = self.work / 'a:b'
        self.pair.rename(bad)
        self.run_tool(bad / 'bin/sp-blood', status=1)
        self.pair = bad / 'other'
        self.stage(1)
        self.assertFalse(self.pair.exists())

    def test_no_overwrites_or_unsafe_inputs(self):
        self.pair.mkdir()
        self.stage(1)
        self.assertFalse(list(self.pair.iterdir()))
        self.pair.rmdir()
        self.pair.symlink_to('absent')
        self.stage(1)
        self.assertTrue(self.pair.is_symlink())
        self.pair.unlink()
        self.mdv.chmod(0o600)
        self.stage(1)
        self.mdv.unlink()
        self.mdv.symlink_to(self.sp)
        self.stage(1)
        self.mdv.unlink()
        os.mkfifo(self.mdv)
        self.stage(1)
        self.assertFalse(self.pair.exists())

    def test_late_collision_leaves_other_file_and_no_launcher(self):
        link = os.link
        def collision(src, dst, **kwargs):
            if dst.name == 'mdv':
                dst.write_bytes(b'other writer')
            link(src, dst, **kwargs)
        with patch.object(os, 'link', collision), self.assertRaises(FileExistsError):
            stage.stage_pair(self.sp, self.mdv, self.pair)
        self.assertEqual((self.pair / 'libexec/renderer/mdv').read_bytes(), b'other writer')
        self.assertFalse((self.pair / 'bin/sp-blood').exists())


@unittest.skipUnless(CANDIDATE, 'pass --candidate DIR for the compiled-pair rehearsal')
class Transition(unittest.TestCase):
    def test_copy_diverge_retain_draft_and_rollback(self):
        with tempfile.TemporaryDirectory() as work:
            root = Path(work).resolve()
            original = root / 'go'
            original.mkdir(mode=0o700)
            day = '2024-02-29'
            note = original / f'{day}.json'
            data = json.dumps(dict(version=3, date=day, content='Original 🪶\r\n')).encode()
            note.write_bytes(data)
            backup = shutil.copytree(original, root / 'backup')
            source = shutil.copytree(backup, root / 'copy')
            home = root / 'trial'
            pages = home / '.sp/pages'
            pages.parent.mkdir(parents=True, mode=0o700)
            editor = root / 'editor'
            executable(editor, 'import sys\nfrom pathlib import Path\nPath(sys.argv[1]).write_text("draft")\nsys.exit(23)')
            env = dict(HOME=str(home), SP_PAGES=str(pages), PATH='/usr/bin:/bin', EDITOR=str(editor))
            sp = CANDIDATE / 'bin/sp-blood'
            migrate = [sys.executable, '-B', CANDIDATE / 'migrate_pages.py', source, pages]

            def run(*args, status=0):
                p = subprocess.run(args, cwd=root, env=env, input=b'', capture_output=True, timeout=10)
                self.assertEqual(p.returncode, status, p.stderr)
                return p.stdout

            self.assertEqual(run(sp, '--version'), stage.VERSION)
            run(*migrate)
            self.assertFalse(pages.exists())
            run(*migrate, '--write')
            self.assertEqual(run(sp, 'read', day), 'Original 🪶\r\n'.encode())
            self.assertIn(b'unchanged=1', run(*migrate))
            run(sp, 'append', day, '--section', 'Work', '--', 'divergent')
            run(sp, 'edit', day, status=23)
            self.assertIn(day.encode(), run(sp, 'recover', '--list'))
            self.assertIn(b'+draft', run(sp, 'recover', day))
            run(*migrate, '--write', status=1)
            saved = shutil.copytree(home, root / 'retained')
            restored = shutil.copytree(backup, root / 'restored')
            for store in (original, backup, source, restored):
                self.assertEqual((store / note.name).read_bytes(), data)
            self.assertIn(b'divergent', (saved / '.sp/pages' / f'{day}.md').read_bytes())
            bundle, = (saved / '.sp/drafts').iterdir()
            self.assertEqual((bundle / f'{day}.md').read_bytes(), b'draft')
            self.assertIn(b'divergent', (bundle / 'base.md').read_bytes())


if __name__ == '__main__':
    unittest.main()

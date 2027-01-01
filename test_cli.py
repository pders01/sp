"""Run against a built sp; no installed reader, editor or user data needed."""

import json
import os
from datetime import datetime, timedelta, timezone
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


if len(sys.argv) < 2:
    raise SystemExit(f'usage: {sys.argv[0]} PATH_TO_SP [unittest options]')
SP = Path(sys.argv.pop(1)).resolve(strict=True)
DAY = '2024-02-29'


class Cli(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve()
        self.pages = self.home / 'work pages; $(false)'
        self.page = self.pages / f'{DAY}.md'
        self.log = self.home / 'argv.json'
        self.reader = self.home / 'mdv'
        self.reader.write_text(f'#!{sys.executable}\n' + '''
import json, os, sys
with open(os.environ['LOG'], 'w') as log:
    json.dump(sys.argv, log)
sys.exit(int(os.environ.get('STATUS', '0')))
''')
        self.reader.chmod(0o700)
        self.editor = self.home / 'fake editor'
        self.editor.symlink_to(self.reader)
        self.env = dict(HOME=str(self.home), PATH=str(self.home), LOG=str(self.log),
                        SP_PAGES=str(self.pages), EDITOR=str(self.editor), TZ='UTC-14')

    def sp(self, *args, status=0):
        self.log.unlink(missing_ok=True)
        result = subprocess.run([SP, *args], env=self.env, cwd=self.home, timeout=5,
                                capture_output=True, stdin=subprocess.DEVNULL)
        self.assertEqual(result.returncode, status, result.stderr)
        return result

    def assert_launch(self, *args):
        self.assertEqual(json.loads(self.log.read_text()), list(map(str, args)))

    def assert_editor(self, live):
        executable, filename = json.loads(self.log.read_text())
        self.assertEqual(executable, str(self.editor))
        draft = Path(filename)
        self.assertEqual(draft.name, live.name)
        self.assertEqual(draft.parent.parent, self.home / '.sp' / 'drafts')
        self.assertNotEqual(draft, live)
        self.assertFalse(draft.parent.exists())

    def test_version_identifies_candidate_before_storage_or_settings(self):
        self.env.update(SP_PAGES='relative', SP_ALIGN='bad', SP_THEME='bad')
        result = self.sp('--version')
        self.assertEqual(result.stdout, b'sp (Blood 0.0.28, unreleased candidate)\n')
        self.assertFalse(result.stderr)
        self.assertFalse(self.log.exists())
        self.assertFalse((self.home / '.sp').exists())

    def test_reader_argv_and_exit_status(self):
        self.pages.mkdir()
        self.page.write_bytes(b'# human\n- agent\n')
        before = self.page.stat().st_mtime_ns
        self.env['STATUS'] = '23'
        self.sp('view', DAY, status=23)
        self.assert_launch(self.reader, '--', self.page)
        for args in [('-n',), ('-n', DAY)]:
            self.assertIn(b'interactive terminal', self.sp(*args, status=1).stderr)
            self.assertFalse(self.log.exists())
        self.assertEqual(self.page.stat().st_mtime_ns, before)
        self.assertEqual(list(self.pages.iterdir()), [self.page])

    def test_view_defaults_to_local_day(self):
        self.pages.mkdir()
        today = datetime.now(timezone(timedelta(hours=14))).date()
        path = self.pages / f'{today}.md'
        path.touch()
        self.sp('view')
        self.assert_launch(self.reader, '--', path)

    def test_search_source_lines_and_disclosure_boundary(self):
        self.pages.mkdir()
        self.page.write_text('# Project\n<!-- Hidden CAFE café -->\n\x1b[2Jcafe cafe\n')
        (self.pages / '2024-01-03.md').write_text('cafe earlier')
        for file in ['2024-03-01.json', '2024-02-31.md', 'other.md']:
            (self.pages / file).write_text('cafe excluded')
        (self.pages / '2024-03-05.md').symlink_to(self.page)
        (self.pages / '2024-03-06.md').mkdir()
        hits = json.loads(self.sp('search', 'cafe', '--json').stdout)
        self.assertEqual([(h['date'], h['line']) for h in hits],
                         [(DAY, 2), (DAY, 3), ('2024-01-03', 1)])
        self.assertEqual(hits[0]['text'], '<!-- Hidden CAFE café -->')
        self.assertNotIn(b'\x1b', self.sp('search', 'cafe').stdout)
        self.assertIn(f'{DAY}:2: <!-- Hidden'.encode(), self.sp('search', 'café').stdout)
        self.assertEqual(json.loads(self.sp('search', '--json', 'missing').stdout), [])
        self.assertFalse(self.log.exists())

    def test_search_missing_root_and_large_page(self):
        self.assertEqual(self.sp('search', 'missing', '--json').stdout, b'[]\n')
        self.assertFalse(self.pages.exists())
        self.pages.mkdir()
        with self.page.open('wb') as page:
            page.truncate(16 * 1024 * 1024 + 1)
        self.assertFalse(self.sp('search', 'missing', '--json', status=1).stdout)

    def test_search_calendar_window_and_arguments(self):
        self.pages.mkdir()
        today = datetime.now(timezone(timedelta(hours=14))).date()
        for delta in [-7, -6, 0, 1]:
            (self.pages / f'{today + timedelta(days=delta)}.md').write_text('--literal')
        result = self.sp('search', '--json', '--since', '7d', '--', '--literal')
        self.assertEqual([r['date'] for r in json.loads(result.stdout)],
                         [str(today), str(today - timedelta(days=6))])
        for args in [[], [''], ['  '], ['--since', '0d', 'x'], ['--since', '7', 'x'],
                     ['--since', '9223372036854775808d', 'x'], ['bad', 'args'], ['--other']]:
            self.sp('search', *args, status=2)

    def test_alignment_is_notebook_only(self):
        for value in ['', 'right', 'Center', 'left ']:
            self.env['SP_ALIGN'] = value
            result = self.sp('-n', status=2)
            self.assertIn(b'SP_ALIGN must be left or center', result.stderr)
            self.assertFalse(self.pages.exists())
        self.pages.mkdir()
        self.page.write_bytes(b'page')
        self.assertEqual(self.sp('read', DAY).stdout, b'page')
        self.sp('view', DAY)
        self.assert_launch(self.reader, '--', self.page)
        self.sp('edit', DAY)
        self.assert_editor(self.page)

    def test_ui_config_is_bounded_literal_and_interactive_only(self):
        store = self.home / '.sp'
        store.mkdir()
        config = store / 'ui.conf'
        os.mkfifo(store / 'config.toml')
        self.assertIn(b'interactive terminal', self.sp('-n', status=1).stderr)
        for data in [b'align=right', b'theme=light\ntheme=auto', b'other=1', b'\xff',
                     b'theme=$(touch secret)', b'#' * (16 * 1024 + 1)]:
            config.write_bytes(data)
            for cmd in ['-n', '-c']:
                error = self.sp(cmd, status=2).stderr
                self.assertIn(b'ui.conf', error)
                self.assertNotIn(b'secret', error)
        self.assertFalse((self.home / 'secret').exists())
        config.unlink()
        for create in [lambda: config.symlink_to('absent'), lambda: os.mkfifo(config)]:
            create()
            self.sp('-n', status=2)
            config.unlink()
        config.write_bytes(b'theme=auto')
        config.chmod(0o666)
        self.sp('-c', status=2)
        config.chmod(0o600)
        self.env['SP_THEME'] = 'blue'
        self.assertIn(b'SP_THEME', self.sp('-c', status=2).stderr)
        config.write_bytes(b'unknown=secret')
        self.sp('append', DAY, '--section', 'Work', '--', 'item')
        self.sp('read', DAY, '--json')
        self.sp('search', 'item')
        self.sp('view', DAY)
        self.sp('edit', DAY)
        self.sp('recover', '--list')
        self.assertEqual(config.read_bytes(), b'unknown=secret')

    def test_calendar_entry_is_interactive_and_read_only(self):
        for args in [[], ['today'], ['yesterday'], ['+3d'], ['-7d'], [DAY]]:
            self.assertIn(b'interactive terminal', self.sp('-c', *args, status=1).stderr)
        for args in [['2023-02-29'], ['9999-12-32'], ['now'], [DAY, DAY]]:
            self.sp('-c', *args, status=2)
        self.env['SP_ALIGN'] = 'right'
        self.assertIn(b'SP_ALIGN', self.sp('-c', status=2).stderr)
        self.assertFalse(self.pages.exists())
        self.assertFalse(self.log.exists())

    def test_calendar_operands(self):
        self.pages.mkdir()
        today = datetime.now(timezone(timedelta(hours=14))).date()
        for value, shift in [('today', 0), ('yesterday', -1), ('tomorrow', 1),
                             ('+2d', 2), ('-10d', -10), ('+0d', 0)]:
            path = self.pages / f'{today + timedelta(days=shift)}.md'
            path.write_text(value)
            self.sp(value)
            self.assert_editor(path)
            self.sp('view', value)
            self.assert_launch(self.reader, '--', path)
            self.assertEqual(self.sp('read', value).stdout, value.encode())
        self.sp(DAY)
        self.assert_editor(self.page)
        self.sp('edit', 'yesterday')
        self.assert_editor(self.pages / f'{today - timedelta(days=1)}.md')

    def test_invalid_operands_never_launch_editor(self):
        for value in ['+d', '++1d', '7d', '-2D', 'yesterday ', '+1.5d',
                      '+9223372036854775807d', '-9223372036854775808d',
                      '-1234567890123456789012d', '2023-02-29', '2024-2-29']:
            self.sp(value, status=2)
            self.assertFalse(self.log.exists())
        self.assertFalse(self.pages.exists())

    def test_relative_operand_respects_legacy(self):
        today = datetime.now(timezone(timedelta(hours=14))).date()
        self.pages.mkdir()
        (self.pages / f'{today}.json').write_text('{}')
        self.assertIn(b'legacy JSON', self.sp('today', status=1).stderr)
        self.assertFalse(self.log.exists())

    def test_read_preserves_bytes_and_empty_pages(self):
        self.pages.mkdir()
        for content in [b'# human\r\n- agent', b'']:
            self.page.write_bytes(content)
            self.assertEqual(self.sp('read', DAY).stdout, content)
            self.assertFalse(self.log.exists())

    def test_read_binary_large_and_nonregular(self):
        self.pages.mkdir()
        data = b'\x00\xff\r\n' + b'x' * (16 * 1024 * 1024)
        self.page.write_bytes(data)
        self.assertEqual(self.sp('read', DAY).stdout, data)
        self.page.unlink()
        os.mkfifo(self.page)
        self.assertFalse(self.sp('read', DAY, status=1).stdout)
        self.page.unlink()
        self.page.mkdir()
        self.assertFalse(self.sp('read', DAY, status=1).stdout)

    def test_read_rejects_linked_root_even_with_trailing_slash(self):
        outside = self.home / 'outside'
        outside.mkdir()
        (outside / self.page.name).write_text('must not read')
        self.pages.symlink_to(outside, target_is_directory=True)
        for suffix in ['', '/', '/.', '//']:
            self.env['SP_PAGES'] = str(self.pages) + suffix
            self.assertFalse(self.sp('read', DAY, status=1).stdout)
        (self.home / '.sp').symlink_to(outside)
        (outside / 'pages').mkdir()
        (outside / 'pages' / self.page.name).write_text('must not read')
        del self.env['SP_PAGES']
        self.assertFalse(self.sp('read', DAY, status=1).stdout)

    def test_read_normalizes_default_store_aliases(self):
        store = self.home / '.sp'
        store.mkdir()
        (store / f'{DAY}.json').write_text('legacy')
        for suffix in ['', '/', '/.', '//']:
            self.env['HOME'] = str(self.home) + suffix
            self.env.pop('SP_PAGES', None)
            self.assertIn(b'legacy JSON', self.sp('read', DAY, status=1).stderr)
            self.env['SP_PAGES'] = str(store / 'pages') + '/.'
            self.assertIn(b'legacy JSON', self.sp('read', DAY, status=1).stderr)
        self.assertFalse((store / 'pages').exists())

    def test_missing_does_not_create(self):
        for args in [('view', DAY), ('read', DAY), ('-n', DAY), ('-n',)]:
            self.assertTrue(self.sp(*args, status=1).stderr)
            self.assertFalse(self.log.exists())
            self.assertFalse(self.pages.exists())

    def test_bad_arguments(self):
        for args in [('view', '2023-02-29'), ('edit', '../2024-01-01'), ('-n', '2024-1-2'),
                     ('read', DAY, 'more'), ('unknown',)]:
            self.sp(*args, status=2)
            self.assertFalse(self.log.exists())
        self.env['SP_PAGES'] = '-option'
        self.sp('edit', DAY, status=2)
        self.assertFalse(self.log.exists())

    def test_editor_gets_one_path(self):
        self.sp('edit', DAY)
        self.assert_editor(self.page)
        self.assertFalse(self.page.exists())

    def test_symlinks_are_not_pages(self):
        self.pages.mkdir()
        target = self.home / 'outside'
        self.page.symlink_to(target)
        self.sp('edit', DAY, status=1)
        self.assertFalse(self.log.exists())
        target.write_text('other file')
        self.assertEqual(self.sp('read', DAY, status=1).stdout, b'')

    def test_legacy_is_not_a_blank_day(self):
        for folder in [self.pages, self.home / '.sp']:
            if folder != self.pages:
                del self.env['SP_PAGES']
            folder.mkdir()
            old = folder / f'{DAY}.json'
            old.write_bytes(b'{"content":"not a Markdown page"}')
            for command in ['read', 'view', 'edit']:
                result = self.sp(command, DAY, status=1)
                self.assertIn(b'legacy JSON', result.stderr)
                self.assertEqual(result.stdout, b'')
                self.assertFalse(self.log.exists())
            self.assertEqual(list(folder.iterdir()), [old])
            self.assertEqual(old.read_bytes(), b'{"content":"not a Markdown page"}')


if __name__ == '__main__':
    unittest.main()

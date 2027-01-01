"""Whole-day reads and serialized agent appends. Synthetic POSIX homes only."""

import fcntl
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
APPEND = ('append', DAY, '--section', 'Work')


class Agent(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve()
        self.pages = self.home / 'custom records'
        self.page = self.pages / f'{DAY}.md'
        self.lock = self.pages / f'.{DAY}.md.lock'
        self.env = dict(HOME=str(self.home), SP_PAGES=str(self.pages), PATH=str(self.home))

    def sp(self, *args, status=0):
        p = subprocess.run([SP, *args], env=self.env, cwd=self.home, timeout=5,
                           stdin=subprocess.DEVNULL, capture_output=True)
        self.assertEqual(p.returncode, status, p.stderr)
        if status:
            self.assertFalse(p.stdout)
            self.assertTrue(p.stderr)
            self.assertNotIn(b'sensitive', p.stderr)
        return p.stdout

    def start(self, *args):
        p = subprocess.Popen([SP, *args], env=self.env, cwd=self.home, stdin=subprocess.PIPE,
                             stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.addCleanup(p.wait)
        self.addCleanup(p.kill)
        return p

    def test_whole_day_alias_flag_orders_missing_and_unicode_whitespace(self):
        for command in ['read', 'shared']:
            self.sp(command, DAY, status=1)
            data = json.loads(self.sp(command, DAY, '--json'))
            self.assertEqual(data, dict(date=DAY, status='missing', content=''))
        self.assertFalse(self.pages.exists())
        self.assertEqual(json.loads(self.sp('shared', '--json', '+0d')), json.loads(self.sp('read', '--json')))
        self.pages.mkdir()
        for content, status in [('', 'no_shared'), ('\u00a0\n\u3000\t', 'no_shared'),
                                ('# human\r\n<!-- hidden -->\n\x00🪶\n- agent', 'ok')]:
            self.page.write_bytes(content.encode())
            for command in ['read', 'shared']:
                self.assertEqual(self.sp(command, DAY), content.encode())
                for args in [(DAY, '--json'), ('--json', DAY)]:
                    self.assertEqual(json.loads(self.sp(command, *args)), dict(date=DAY, status=status, content=content))
        self.assertEqual(list(self.pages.iterdir()), [self.page])

    def test_invalid_utf8_arguments_or_page_never_become_replacement_characters(self):
        for args in [(*APPEND, '--', b'sensitive\xff'), ('append', DAY, '--section', b'\xf0', '--', 'v'),
                     (*APPEND, '--source', b'\x80', '--', 'v')]:
            self.sp(*args, status=2)
        self.assertFalse(self.pages.exists())
        self.pages.mkdir()
        binary = b'sensitive\xff\0'
        self.page.write_bytes(binary)
        self.sp('read', '--json', DAY, status=1)
        self.sp('shared', DAY, '--json', status=1)
        self.sp(*APPEND, '--', 'more', status=1)
        self.assertEqual(self.sp('read', DAY), binary)

    def test_json_order_repetitions_default_source_and_silent_retry(self):
        report = json.loads(self.sp(*APPEND, '--json', '--', '- one', 'two', 'one', '- two', 'one'))
        self.assertEqual(report, dict(date=DAY, section='Work', source='sp', added_bullets=['one', 'two'],
                                      duplicate_bullets=['one', 'two', 'one']))
        report = json.loads(self.sp('append', '--json', '--source', 'runner', '--section', 'Work', '--',
                                    DAY, 'one', 'three', '- three', 'two', '--help'))
        self.assertEqual(report, dict(date=DAY, section='Work', source='runner', added_bullets=['three', '--help'],
                                      duplicate_bullets=['one', 'three', 'two']))
        self.assertEqual(self.page.read_bytes(), b'### Work\n\n- one\n- two\n- three\n- --help\n')
        before = self.page.stat()
        self.assertFalse(self.sp(*APPEND, '--', 'one', 'two'))
        report = json.loads(self.sp(*APPEND, '--json', '--', 'one', 'one'))
        self.assertEqual(report['added_bullets'], [])
        self.assertEqual(report['duplicate_bullets'], ['one', 'one'])
        self.assertEqual((self.page.stat().st_ino, self.page.stat().st_mtime_ns), (before.st_ino, before.st_mtime_ns))
        self.assertEqual(set(self.pages.iterdir()), {self.page, self.lock})
        for path in (self.page, self.lock):
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
        self.page.write_text('### Work\n- rewritten')
        self.assertFalse(self.sp(*APPEND, '--', 'one'))
        self.assertEqual(self.page.read_bytes(), b'### Work\n- rewritten\n- one\n')

    def test_section_boundaries_fence_lengths_and_exact_content(self):
        self.pages.mkdir()
        prefix = ('🪶\r\n- before\r\n  ###\tWork ##\r\né\n   ````md\n```\n### Work\n- code\n`````\n'
                  '  ~~~js\n🪶\n## ignored\n~~~ \n#### Detail\n   - existing\r\n    - deep\n- case \n')
        suffix = '  ## Next\n- outside\n'
        self.page.write_bytes((prefix + suffix).encode())
        added = ['before', 'code', 'deep', 'outside', 'case', 'Existing']
        result = json.loads(self.sp(*APPEND, '--json', '--', 'existing', *added))
        self.assertEqual(result['added_bullets'], added)
        self.assertEqual(result['duplicate_bullets'], ['existing'])
        block = ''.join('- ' + item + '\n' for item in added) + '\n'
        self.assertEqual(self.page.read_bytes(), (prefix + block + suffix).encode())
        for body in ['🪶', 'é\n', '```bad`info\n\n']:
            self.page.write_text(body)
            self.sp(*APPEND, '--', 'note')
            self.assertEqual(self.page.read_text(), body.rstrip('\n') + '\n\n### Work\n\n- note\n')

    def test_ambiguous_or_unclosed_refused_even_on_duplicate(self):
        self.pages.mkdir()
        for more in ['### Work', '## Other\n### Work ###', '```\n~~~', '~~~~\n~~~', '~~~\n    ~~~']:
            text = '### Work\n- sensitive\n' + more
            self.page.write_text(text)
            self.sp(*APPEND, '--json', '--', 'sensitive', status=1)
            self.assertEqual(self.page.read_text(), text)

    def test_validation_precedes_storage(self):
        for date in ['today', '+1d', '2023-02-29', '2024-2-29', '--help', '../bad']:
            self.sp('append', '--section', 'Work', '--', date, 'sensitive', status=2)
        for text in ['', ' leading', 'trailing\u3000', 'a\nline', 'a\x7f', 'a\u0085b', 'a\u2028b', 'a\u2029b',
                     '# Heading', '- - nested', '- * list', '+ item', '```md', '~~~', 'é' * 4097]:
            self.sp(*APPEND, '--', 'sensitive', text, status=2)
        for section in ['# Work', 'Work #', 'a~b', '`', 'é' * 101]:
            self.sp('append', DAY, '--section', section, '--', 'sensitive', status=2)
        for source in ['', 'source\r', 'é' * 251]:
            self.sp(*APPEND, '--source', source, '--', 'sensitive', status=2)
        for args in [(), ('one',), ('--',), ('--json', '--json', '--', 'one'), ('--other', '--', 'one'),
                     ('--section', 'Work', '--', 'one'), ('--', *(['x'] * 1001))]:
            self.sp(*APPEND, *args, status=2)
        self.sp('append', DAY, '--', 'one', status=2)
        self.assertFalse(self.pages.exists())
        self.sp('append', '0000-02-29', '--section', 'é' * 100, '--source', 'é' * 250, '--', 'é' * 4096)

    def test_store_guards_prevent_legacy_shadowing_and_unsafe_publication(self):
        self.pages.mkdir()
        for path in [self.page.with_suffix('.json'), self.pages / 'privacy.json', self.page, self.lock]:
            path.symlink_to('absent')
            self.sp(*APPEND, '--', 'sensitive', status=1)
            self.assertTrue(path.is_symlink())
            path.unlink()
        self.page.write_bytes(b'old')
        os.link(self.page, self.home / 'alias')
        self.sp(*APPEND, '--', 'sensitive', status=1)
        self.assertEqual(self.page.read_bytes(), b'old')
        del self.env['SP_PAGES']
        store = self.home / '.sp'
        store.mkdir()
        (store / f'{DAY}.json').touch()
        self.sp(*APPEND, '--', 'sensitive', status=1)
        self.sp('read', DAY, '--json', status=1)
        self.assertFalse((store / 'pages').exists())

    def test_json_rejects_hardlinks_but_raw_read_keeps_byte_contract(self):
        self.pages.mkdir()
        original = self.home / 'elsewhere'
        original.write_bytes(b'sensitive')
        os.link(original, self.page)
        for command in ('read', 'shared'):
            self.sp(command, '--json', DAY, status=1)
            self.assertEqual(self.sp(command, DAY), b'sensitive')

    def test_drafts_cannot_be_designated_as_agent_notebook(self):
        drafts = self.home / '.sp' / 'drafts'
        folder = drafts / 'bundle'
        folder.mkdir(parents=True, mode=0o700)
        draft = folder / self.page.name
        draft.write_bytes(b'sensitive')
        alias = self.home / 'alias'
        alias.symlink_to(drafts)
        for root in [folder, alias / 'bundle', self.home / '.SP' / 'Drafts' / 'bundle']:
            self.env['SP_PAGES'] = str(root)
            self.sp('read', DAY, status=1)
            self.sp('shared', DAY, '--json', status=1)
            self.sp(*APPEND, '--', 'new', status=1)
        self.assertEqual(draft.read_bytes(), b'sensitive')
        self.assertEqual(list(folder.iterdir()), [draft])

    def test_default_guard_covers_aliases_before_and_after_first_page(self):
        store = self.home / '.sp'
        store.mkdir()
        pages = store / 'pages'
        alias = self.home / 'alias'
        alias.symlink_to(store)
        roots = [store / 'Pages', self.home / '.SP' / 'pages', alias / 'pages']
        marker = store / 'privacy.json'
        marker.symlink_to('absent')
        for exists in (False, True):
            if exists:
                pages.mkdir()
                (pages / self.page.name).write_bytes(b'sensitive')
            for root in roots:
                self.env['SP_PAGES'] = str(root)
                self.sp('read', DAY, '--json', status=1)
                self.sp(*APPEND, '--', 'new', status=1)
            self.assertEqual(pages.exists(), exists)
        self.assertEqual((pages / self.page.name).read_bytes(), b'sensitive')
        other = self.home / 'separate' / 'pages'
        other.parent.mkdir()
        self.env['SP_PAGES'] = str(other)
        self.sp(*APPEND, '--', 'allowed')
        self.assertIn('allowed', json.loads(self.sp('shared', '--json', DAY))['content'])
        self.assertFalse((store / 'drafts').exists())
        marker.unlink()
        (pages / self.page.name).unlink()
        (store / f'{DAY}.json').touch()
        for root in roots:
            self.env['SP_PAGES'] = str(root)
            self.sp(*APPEND, '--', 'new', status=1)
            self.sp('read', DAY, '--json', status=1)

    def test_contending_first_writers_and_retry_share_the_same_lock(self):
        del self.env['SP_PAGES']
        processes = [self.start(*APPEND, '--json', '--', f'item {i}', 'common') for i in range(12)]
        added = []
        for process in processes:
            out, err = process.communicate(timeout=10)
            self.assertEqual(process.returncode, 0, err)
            added.extend(json.loads(out)['added_bullets'])
        expected = [f'item {i}' for i in range(12)] + ['common']
        self.assertCountEqual(added, expected)
        body = self.sp('read', DAY).decode().splitlines()
        self.assertCountEqual(body[2:], ['- ' + item for item in expected])
        self.assertEqual(json.loads(self.sp(*APPEND, '--json', '--', *expected))['duplicate_bullets'], expected)

    def test_reads_after_lock_and_conflicts_with_stale_editor(self):
        self.pages.mkdir()
        with self.lock.open('wb') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            pending = self.start(*APPEND, '--', 'after')
            with self.assertRaises(subprocess.TimeoutExpired):
                pending.wait(timeout=0.15)
            self.page.write_bytes(b'### Work\n- during\n')
        _, err = pending.communicate(timeout=5)
        self.assertEqual(pending.returncode, 0, err)
        self.assertEqual(self.page.read_bytes(), b'### Work\n- during\n- after\n')
        editor = self.home / 'editor'
        editor.write_text(f'#!{sys.executable}\nfrom pathlib import Path\nimport sys\n'
                          'print("ready", flush=True)\ninput()\nPath(sys.argv[1]).write_text("human change")\n')
        editor.chmod(0o700)
        self.env['EDITOR'] = str(editor)
        editing = self.start('edit', DAY)
        self.assertTrue(select.select([editing.stdout], [], [], 5)[0])
        self.assertEqual(editing.stdout.readline(), b'ready\n')
        self.sp(*APPEND, '--', 'later')
        _, err = editing.communicate(b'\n', timeout=5)
        self.assertEqual(editing.returncode, 3, err)
        self.assertTrue(self.page.read_bytes().endswith(b'- later\n'))
        self.assertIn(b'+human change', self.sp('recover', DAY))


if __name__ == '__main__':
    unittest.main()

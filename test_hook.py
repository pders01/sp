"""Run the actual docs helper in a disposable outbox, without installing a hook."""

import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


if len(sys.argv) < 2:
    raise SystemExit(f'usage: {sys.argv[0]} PATH_TO_SP [unittest options]')
SP = Path(sys.argv.pop(1)).resolve(strict=True)
DOC = Path(__file__).resolve().parent / 'docs' / 'agent-hooks.md'
DAY = '2024-02-29'


class Hook(unittest.TestCase):
    def test_manifest_date_and_literal_argv(self):
        with tempfile.TemporaryDirectory() as work:
            home = Path(work).resolve()
            pages = home / 'pages'
            outbox = home / 'outbox'
            outbox.mkdir()
            log = home / 'argv'
            wrapper = home / 'record argv'
            wrapper.write_text(f'#!{sys.executable}\nimport json, os, sys\nfrom pathlib import Path\n'
                               'Path("argv").write_text(json.dumps(sys.argv[1:]))\n'
                               f'os.execv({str(SP)!r}, ["sp", *sys.argv[1:]])\n')
            wrapper.chmod(0o700)
            helper = home / 'helper.py'
            code = DOC.read_text().split('```python\n', 1)[1].split('```', 1)[0]
            helper.write_text(code.replace('/absolute/path/to/sp', str(wrapper))
                              .replace('/absolute/path/to/public-sp-outbox', str(outbox)))
            bullets = ['- literal $(touch unexpected)', '--help']
            manifest = outbox / 'sample.json'
            for date in ['--help', '2023-02-29', '2024-2-29', DAY, DAY]:
                manifest.write_text(json.dumps(dict(date=date, section='Work', source='runner', bullets=bullets)))
                p = subprocess.run([sys.executable, helper], input=b'{"session_id":"sample"}', cwd=home,
                                   env=dict(HOME=str(home), SP_PAGES=str(pages)), capture_output=True, timeout=8)
                self.assertEqual(p.returncode, 0 if date == DAY else 1, p.stderr)
                self.assertTrue(manifest.exists())
                self.assertFalse(p.stdout)
                if date != DAY:
                    self.assertFalse(log.exists())
                    self.assertFalse(pages.exists())
            self.assertEqual(json.loads(log.read_text()), ['append', '--section', 'Work', '--source', 'runner',
                                                          '--json', '--', DAY, *bullets])
            self.assertEqual((pages / f'{DAY}.md').read_text(), '### Work\n\n- literal $(touch unexpected)\n- --help\n')
            self.assertFalse((home / 'unexpected').exists())


if __name__ == '__main__':
    unittest.main()

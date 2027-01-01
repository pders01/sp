"""POSIX PTY tests of the built notebook. Only synthetic pages and fake tools."""

from datetime import date
import fcntl
import json
import os
from pathlib import Path
import pty
import re
import select
import struct
import subprocess
import sys
import tempfile
import termios
import time
import unicodedata
import unittest


if len(sys.argv) < 2:
    raise SystemExit(f'usage: {sys.argv[0]} PATH_TO_SP [unittest options]')
SP = Path(sys.argv.pop(1)).resolve(strict=True)
EARLY = '2024-01-02'
LATE = '2024-02-29'


class Notebook(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name).resolve()
        self.pages = self.home / 'my pages'
        self.pages.mkdir()
        for day in [EARLY, LATE]:
            (self.pages / f'{day}.md').write_text(''.join(f'{day} row {i}\n' for i in range(25)))
        (self.pages / '2024-02-30.md').write_text('invalid date')
        (self.pages / '2024-03-15.json').write_text('not a Markdown page')
        self.log = self.home / 'renders'
        self.env = dict(HOME=str(self.home), SP_PAGES=str(self.pages), PATH=str(self.home),
                        EDITOR='editor', TERM='xterm-256color', LOG=str(self.log))
        self.tool('mdv', '''
import json, os, sys, time
page = sys.stdin.read()
with open(os.environ['LOG'], 'a') as log:
    print(json.dumps([sys.argv[1:], page]), file=log)
if os.environ.get('FAIL') or page.startswith('broken'):
    sys.exit(7)
if page.startswith('slow'):
    time.sleep(float(os.environ.get('DELAY', '0.3')))
print(page, end='')
''')
        self.tool('editor', '''
import sys, termios
assert termios.tcgetattr(0)[3] & termios.ICANON
with open(sys.argv[1], 'w') as page:
    page.write('Edited in terminal')
''')
        self.master, self.slave = pty.openpty()
        self.addCleanup(os.close, self.master)
        self.addCleanup(os.close, self.slave)
        self.resize(64, 12)
        self.before = termios.tcgetattr(self.slave)

    def tool(self, name, source):
        path = self.home / name
        path.write_text(f'#!{sys.executable}\n' + source)
        path.chmod(0o700)

    def resize(self, cols, rows):
        size = struct.pack('HHHH', rows, cols, 0, 0)
        fcntl.ioctl(self.slave, termios.TIOCSWINSZ, size)

    def start(self, *args, mode='-n'):
        self.process = subprocess.Popen([SP, mode, *args], env=self.env, cwd=self.home,
                                        stdin=self.slave, stdout=self.slave, stderr=self.slave)
        self.addCleanup(self.process.wait)
        self.addCleanup(self.process.kill)

    def until(self, text):
        output = b''
        deadline = time.monotonic() + 5
        while text not in output:
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not select.select([self.master], [], [], remaining)[0]:
                self.fail(f'missing {text!r} in {output[-400:]!r}')
            output += os.read(self.master, 65536)
        return output

    def restored(self, status):
        self.assertEqual(self.process.wait(timeout=5), status)
        output = self.until(b'\x1b[?1049l')
        self.assertIn(b'\x1b[?25h', output)
        # Exercise canonical input again, also clearing macOS's transient PENDIN.
        os.write(self.master, b'probe\n')
        self.assertTrue(select.select([self.slave], [], [], 1)[0])
        self.assertEqual(os.read(self.slave, 64), b'probe\n')
        self.assertEqual(termios.tcgetattr(self.slave), self.before)
        return output

    def renders(self):
        return [json.loads(line) for line in self.log.read_text().splitlines()]

    def wait_for_render(self, prefix):
        deadline = time.monotonic() + 3
        while time.monotonic() < deadline:
            if self.log.exists() and any(page.startswith(prefix) for _, page in self.renders()):
                return
            time.sleep(.01)
        self.fail(f'missing render of {prefix}')

    def assert_fits(self, frame, cols, height):
        width = min(cols - 4, 84)
        left = (cols - width) // 2 + 1 if self.env.get('SP_ALIGN') == 'center' else 3
        for row, col, data in re.findall(rb'\x1b\[(\d+);(\d+)H(.*?)(?=\x1b\[\d+;\d+H|$)', frame):
            text = re.sub(rb'\x1b\[[\d;]*[mK]', b'', data)
            self.assertLessEqual(int(row), height)
            if text:
                self.assertEqual(int(col), left)
                cells = sum(2 if unicodedata.east_asian_width(ch) in 'WF' else 1
                            for ch in text.decode() if not unicodedata.combining(ch))
                self.assertLessEqual(cells, width, text)

    def calendar_frame(self, key, day):
        if key:
            os.write(self.master, key)
        frame = self.until(b'q quit')
        self.assertIn(day.encode(), frame)
        self.assertIn(b'\x1b[7m', frame)
        return frame

    def test_preview_ready_reuses_render_and_preserves_scroll(self):
        self.env['SP_ALIGN'] = 'center'
        self.resize(120, 16)
        self.start(LATE, mode='-c')
        first = self.calendar_frame(b'', LATE)
        self.assertNotIn(b'row 0', first)
        frame = self.until(b'2024-02-29 row 2')
        self.assert_fits(frame, 120, 16)
        self.assertNotIn(b'row 3', frame)
        self.assertIn(b'\x1b[12;19H\x1b[1K2024-02-29 row 0', frame)
        self.assertEqual(self.renders()[0][0][4], '84')
        os.write(self.master, b'\r')
        page = self.until(b'q quit')
        self.assertIn(b'2024-02-29 row 11', page)
        self.assertNotIn(b'Loading', page)
        os.write(self.master, b'f')
        self.assertIn(b'2024-02-29 row 11', self.until(b'q quit'))
        self.assertIn(b'2024-02-29 row 0', self.calendar_frame(b'c', LATE))
        os.write(self.master, b'\r')
        page = self.until(b'q quit')
        self.assertIn(b'2024-02-29 row 11', page)
        self.assertNotIn(b'2024-02-29 row 0', page)
        self.assertEqual(sum(body.startswith(LATE) for _, body in self.renders()), 1)
        os.write(self.master, b'q')
        self.restored(0)

    def test_preview_enter_adopts_job_after_transient_index_shift(self):
        (self.pages / f'{LATE}.md').write_text('slow selected body')
        self.resize(80, 20)
        self.start('2024-02-28', mode='-c')
        self.assertIn(b'No page', self.calendar_frame(b'', '2024-02-28'))
        self.calendar_frame(b'l', LATE)
        self.wait_for_render('slow selected')
        os.write(self.master, b'\re')
        frame = self.until(b'slow selected body')
        self.assertIn(b'sp / Notebook', frame)
        self.assertEqual(sum(body.startswith('slow') for _, body in self.renders()), 1)
        self.assertEqual((self.pages / f'{LATE}.md').read_text(), 'slow selected body')
        os.write(self.master, b'q')
        self.restored(0)

    def test_preview_cancel_slow_and_refresh_replaced_day(self):
        target = self.pages / f'{LATE}.md'
        target.write_text('slow obsolete')
        previous = self.pages / '2024-02-28.md'
        previous.write_text('previous day')
        self.env['DELAY'] = '8'
        self.resize(80, 18)
        self.start(LATE, mode='-c')
        self.calendar_frame(b'', LATE)
        self.wait_for_render('slow obsolete')
        self.assertNotIn(b'slow obsolete', self.calendar_frame(b'h', '2024-02-28'))
        frame = self.until(b'previous day')
        self.assertNotIn(b'slow obsolete', frame)
        target.write_text('original body')
        self.assertNotIn(b'previous day', self.calendar_frame(b'l', LATE))
        self.until(b'original body')
        replacement = self.home / 'replacement'
        replacement.write_text('updated notes')
        stamp = target.stat().st_mtime_ns
        os.utime(replacement, ns=(stamp, stamp))
        replacement.replace(target)
        self.assertNotIn(b'original body', self.calendar_frame(b'r', LATE))
        self.until(b'updated notes')
        target.unlink()
        target.symlink_to(previous)
        frame = self.calendar_frame(b'r', LATE)
        self.assertNotIn(b'updated notes', frame)
        self.assertIn(b'No page', frame)
        os.write(self.master, b'q')
        self.restored(0)
        self.assertEqual(len(self.renders()), 4)

    def test_preview_resize_width_and_short_pane(self):
        self.env['NO_COLOR'] = '1'
        self.resize(186, 15)
        self.start(LATE, mode='-c')
        self.calendar_frame(b'', LATE)
        self.assertFalse(select.select([self.master], [], [], .14)[0])
        self.assertFalse(self.log.exists())
        self.resize(186, 21)
        self.until(b'2024-02-29 row 7')
        self.resize(100, 17)
        frame = self.calendar_frame(b'', LATE)
        self.assertIn(b'row 3', frame)
        self.assertNotIn(b'row 4', frame)
        self.resize(24, 16)
        frame = self.until(b'2024-02-29 row 2')
        self.assert_fits(frame, 24, 16)
        self.resize(24, 6)
        self.assertNotIn(b'row 0', self.calendar_frame(b'', LATE))
        os.write(self.master, b'q')
        self.restored(0)
        self.assertEqual([(a[4], a[-2]) for a, _ in self.renders()], [('84', 'never'), ('20', 'never')])

    def test_preview_skips_empty_oversized_and_fast_intermediate_days(self):
        target = self.pages / f'{LATE}.md'
        target.write_text('oversized\n' + 'x\n' * 131072)
        (self.pages / '2024-02-28.md').touch()
        (self.pages / '2024-02-27.md').write_text('intermediate')
        (self.pages / '2024-02-26.md').write_text('settled')
        self.resize(80, 18)
        self.start(LATE, mode='-c')
        self.assertIn(b'Enter to read', self.calendar_frame(b'', LATE))
        self.assertIn(b'Empty page', self.calendar_frame(b'h', '2024-02-28'))
        self.calendar_frame(b'h', '2024-02-27')
        self.calendar_frame(b'h', '2024-02-26')
        self.until(b'settled')
        self.assertEqual([body for _, body in self.renders()], ['settled'])
        os.write(self.master, b'q')
        self.restored(0)

    def test_preview_render_failure_is_nonfatal_and_not_retried_on_idle(self):
        target = self.pages / f'{LATE}.md'
        target.write_text('unsafe\x1b[2J body')
        self.resize(80, 18)
        self.start(LATE, mode='-c')
        self.calendar_frame(b'', LATE)
        frame = self.until(b'Preview unavailable')
        self.assertNotIn(b'\x1b[2J', frame)
        self.assertFalse(select.select([self.master], [], [], .14)[0])
        self.assertEqual(len(self.renders()), 1)
        target.write_text('safe now')
        self.calendar_frame(b'r', LATE)
        self.until(b'safe now')
        os.write(self.master, b'q')
        self.restored(0)

    def test_preview_enter_rechecks_day_while_in_flight(self):
        target = self.pages / f'{LATE}.md'
        target.write_text('slow stale content')
        self.env['DELAY'] = '8'
        self.resize(80, 18)
        self.start(LATE, mode='-c')
        self.calendar_frame(b'', LATE)
        self.wait_for_render('slow stale')
        target.write_text('current content')
        os.write(self.master, b'\r')
        frame = self.until(b'current content')
        self.assertNotIn(b'slow stale', frame)
        self.assertIn(b'sp / Notebook', frame)
        os.write(self.master, b'q')
        self.restored(0)

    def test_preview_bounded_cache_keeps_original_day(self):
        for day in range(1, 8):
            (self.pages / f'2023-08-{day:02d}.md').write_text(f'preview {day}')
        self.resize(80, 18)
        self.start(LATE)
        self.until(b'q quit')
        self.calendar_frame(b'c', LATE)
        for day in range(1, 8):
            os.write(self.master, f'd2023-08-{day:02d}\r'.encode())
            self.until(f'preview {day}'.encode())
        os.write(self.master, b'd2023-08-01\r')
        self.until(b'preview 1')
        self.assertEqual(sum(body == 'preview 1' for _, body in self.renders()), 2)
        os.write(self.master, b'\x1b')
        frame = self.until(b'q quit')
        self.assertIn(b'2024-02-29 row 0', frame)
        self.assertNotIn(b'Loading', frame)
        self.assertEqual(sum(body.startswith(LATE) for _, body in self.renders()), 1)
        os.write(self.master, b'q')
        self.restored(0)

    def test_preview_changed_during_render_rechecks_revision(self):
        target = self.pages / f'{LATE}.md'
        target.write_text('slow stale content')
        self.resize(80, 18)
        self.start(LATE, mode='-c')
        self.calendar_frame(b'', LATE)
        self.wait_for_render('slow stale')
        target.write_text('replacement content')
        frame = self.until(b'replacement content')
        self.assertNotIn(b'slow stale content', frame)
        self.assertEqual(len(self.renders()), 2)
        os.write(self.master, b'q')
        self.restored(0)

    def year_frame(self, key, day):
        frame = self.calendar_frame(key, day)
        months = b'Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec'.split()
        plain = re.sub(rb'\x1b\[[\d;]*m', b'', frame)
        self.assertRegex(plain, rb'\[' + months[int(day[5:7]) - 1] + rb'[a-z]*\]')
        return frame

    def test_year_responsive_rows_and_preferred_day(self):
        self.env.update(SP_ALIGN='center', NO_COLOR='1')
        self.resize(120, 14)
        self.start('2024-01-31', mode='-c')
        self.calendar_frame(b'', '2024-01-31')
        frame = self.year_frame(b'y', '2024-01-31')
        self.assertIn(b'2024  2 saved', frame)
        self.assertIn(b'April', frame)
        self.assertNotIn(b'\x1b[1;36m', frame)
        for cols, rows in [(120, 14), (80, 18), (74, 12), (73, 15), (52, 12),
                           (44, 10), (43, 9), (37, 8), (24, 6)]:
            if cols != 120:
                self.resize(cols, rows)
                self.assert_fits(self.year_frame(b'', '2024-01-31'), cols, rows)
            frame = self.year_frame(b'\x1b[B', LATE)
            self.assert_fits(frame, cols, rows)
            self.assertNotIn(b'Month1', frame)
            if cols == 24:
                self.assertIn(b'21        31', frame)
                self.assertIn('········●'.encode(), re.sub(rb'\x1b\[[\d;]*m', b'', frame))
            self.assert_fits(self.year_frame(b'k', '2024-01-31'), cols, rows)
        for key, day in [(b'l', LATE), (b'L', '2025-02-28'), (b'\x1b[5~', LATE),
                         (b'\x1b[C', '2024-03-31'), (b'H', '2023-03-31'),
                         (b'\x1b[6~', '2024-03-31'), (b'G', '2024-12-31'),
                         (b'l', '2025-01-31'), (b'h', '2024-12-31'),
                         (b'\x1b[H', '2024-01-31'), (b'\x1b[F', '2024-12-31'),
                         (b'gl', LATE)]:
            self.year_frame(key, day)
        self.assertIn(b'February 2024', self.calendar_frame(b'\x1b', LATE))
        self.calendar_frame(b'L', '2024-03-31')
        self.year_frame(b'yh', LATE)
        self.assertIn(b'February 2024', self.calendar_frame(b'\r', LATE))
        self.calendar_frame(b'L', '2024-03-31')
        os.write(self.master, b'q')
        self.restored(0)
        self.assertFalse(self.log.exists())

    def test_year_counts_last_day_refresh_help_and_no_renderer(self):
        self.resize(88, 24)
        (self.pages / '2024-12-31.md').touch()
        (self.pages / '2024-01-01.md').write_text('one')
        (self.pages / '2024-04-01.md').symlink_to(self.pages / f'{LATE}.md')
        self.start('2024-12-30', mode='-c')
        self.calendar_frame(b'', '2024-12-30')
        frame = self.year_frame(b'y', '2024-12-30')
        plain = re.sub(rb'\x1b\[[\d;]*m', b'', frame)
        self.assertIn(b'2024  4 saved', plain)
        self.assert_fits(frame, 88, 24)
        self.assertIn(b'\x1b[2m' + '·'.encode(), frame)
        self.assertIn(b'\x1b[1;36m' + '●'.encode(), frame)
        self.assertIn(b'[\x1b[1;36m\x1b[7mDecember\x1b[0m]', frame)
        lines = {int(row): data.decode() for row, data in
                 re.findall(rb'\x1b\[(\d+);3H\x1b\[1K([^\x1b]*)', plain)}
        self.assertEqual(lines[3], ' Month        1       5        10        15        20        25          31     Days')
        self.assertEqual(lines[22], '2024-12-30')
        self.assertIn('j/k move', lines[24])
        lengths = [31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31]
        for i, length in enumerate(lengths):
            line = lines[5 + i + i // 3]
            saved = {0: [1, 2], 1: [29], 11: [31]}.get(i, [])
            marks = ' '.join('●' if d in saved else '·' for d in range(1, length + 1))
            self.assertEqual(line[14:75], marks.ljust(61))
            self.assertEqual(line[75:], str(len(saved)).rjust(9))
        (self.pages / '2024-12-31.md').unlink()
        self.assertIn(b'2024  3 saved', self.year_frame(b'r', '2024-12-30'))
        self.assertIn(b'38;5;30m', self.year_frame(b'\x14', '2024-12-30'))
        os.write(self.master, b'\x1bOP')
        self.assertIn(b'Year activity', self.until(b'q close'))
        self.year_frame(b'?', '2024-12-30')
        self.year_frame(b'd0000-01-01\rHhk', '0000-01-01')
        self.year_frame(b'd9999-12-31\rLlj', '9999-12-31')
        self.year_frame(b't', str(date.today()))
        self.assertFalse(select.select([self.master], [], [], .14)[0])
        self.assertFalse(self.log.exists())
        os.write(self.master, b'q')
        self.restored(0)

    def test_year_search_returns_to_cursor_results_and_notebook_offset(self):
        self.start()
        self.until(b'q quit')
        self.top_row(b'f', 7)
        self.calendar_frame(b'c', LATE)
        self.year_frame(b'd2024-01-31\ryl', LATE)
        os.write(self.master, b'\x10row 0\r')
        frame = self.until(b'Enter open')
        self.assertIn(b'> 2024-02-29:1', frame)
        os.write(self.master, b'\x1b[B\r')
        self.until(b'2024-01-02 row 0')
        os.write(self.master, b'\x1b')
        self.assertIn(b'> 2024-01-02:1', self.until(b'Enter open'))
        self.year_frame(b'\x1b', LATE)
        self.year_frame(b'l', '2024-03-31')
        self.assertIn(b'March 2024', self.calendar_frame(b'y', '2024-03-31'))
        self.top_row(b'\x1b', 7)
        os.write(self.master, b'q')
        self.restored(0)

    def test_year_suspends_inflight_preview_until_month_returns(self):
        target = self.pages / f'{LATE}.md'
        target.write_text('slow pending preview')
        self.resize(80, 18)
        self.start(LATE, mode='-c')
        self.calendar_frame(b'', LATE)
        self.wait_for_render('slow pending')
        self.year_frame(b'y', LATE)
        self.assertFalse(select.select([self.master], [], [], .45)[0])
        target.write_text('new content')
        self.year_frame(b'r', LATE)
        self.assertEqual(len(self.renders()), 1)
        self.calendar_frame(b'\x1b', LATE)
        frame = self.until(b'new content')
        self.assertNotIn(b'slow pending', frame)
        os.write(self.master, b'q')
        self.restored(0)

    def test_calendar_root_search_source_and_cancel(self):
        (self.pages / f'{EARLY}.md').write_text('# Day\n<!-- hidden phrase -->\n')
        self.start('2024-03-02', mode='-c')
        self.calendar_frame(b'', '2024-03-02')
        self.calendar_frame(b'k', '2024-02-24')
        os.write(self.master, b'/hidden\r')
        frame = self.until(b'Enter open')
        self.assertIn(b'2024-01-02:2', frame)
        os.write(self.master, b'\r')
        self.until(b'Esc results')
        os.write(self.master, b'\x1b')
        self.until(b'Enter open')
        self.calendar_frame(b'\x1b', '2024-02-24')
        os.write(self.master, b'\x10unsubmitted')
        self.until(b'Enter find')
        self.calendar_frame(b'\x1b', '2024-02-24')
        os.write(self.master, b'\x1b')
        self.restored(0)

    def test_calendar_grid_and_month_steps(self):
        before = {f.name: f.stat().st_mtime_ns for f in self.pages.iterdir()}
        self.start('2024-01-31', mode='-c')
        frame = self.calendar_frame(b'', '2024-01-31')
        self.assertIn(b'sp / Calendar', frame)
        self.assertIn(b'Mo     Tu     We     Th     Fr     Sa     Su', frame)
        self.assertIn(b'\x1b[1K   1 ', frame)  # January 1 was Monday.
        frame = self.calendar_frame(b'L', LATE)
        self.assertIn(b'February 2024', frame)
        self.assertIn('2024-02-29  ● saved'.encode(), frame)
        self.assertIn('[29]●'.encode(), re.sub(rb'\x1b\[[\d;]*m', b'', frame))
        self.assertIn(b'\x1b[1K' + b' ' * 24 + b'1 ', frame)  # Thursday
        for key, day in [(b'\x1b[6~', '2024-03-31'), (b'\x1b[5~', LATE),
                         (b'H', '2024-01-31'), (b'l', '2024-02-01'),
                         (b'j', '2024-02-08'), (b'\x1b[A', '2024-02-01'),
                         (b'\x1b[D', '2024-01-31'), (b'\x1b[C', '2024-02-01'),
                         (b'G', LATE), (b'\x1b[H', '2024-02-01'),
                         (b'\x1b[F', LATE), (b'g', '2024-02-01'),
                         (b'\x1b[B', '2024-02-08'), (b'k', '2024-02-01'),
                         (b'h', '2024-01-31'), (b'd2023-01-31\rL', '2023-02-28'),
                         (b'L', '2023-03-31'), (b'd0000-01-01\rhHk', '0000-01-01'),
                         (b'd9999-12-31\rlLj', '9999-12-31')]:
            self.calendar_frame(key, day)
        os.write(self.master, b'\x1b')
        self.restored(0)
        self.assertEqual(before, {f.name: f.stat().st_mtime_ns for f in self.pages.iterdir()})
        self.assertFalse(self.log.exists())

    def test_calendar_today_mono_refresh_and_resize(self):
        self.env.update(SP_ALIGN='center', NO_COLOR='1')
        self.resize(186, 16)
        today = str(date.today())
        self.start(mode='-c')
        frame = self.calendar_frame(b'', today)
        self.assertIn(b'* today', frame)
        self.assertIn(b'\x1b[4m\x1b[7m', frame)
        self.assertNotIn(b'\x1b[1;36m', frame)
        self.assert_fits(frame, 186, 16)
        target = self.pages / f'{today}.md'
        target.touch()
        self.assertNotIn('● saved'.encode(), self.calendar_frame(b't', today))
        self.assertIn('● saved'.encode(), self.calendar_frame(b'r', today))
        for cols, rows in [(52, 11), (45, 10), (38, 9), (31, 8), (24, 6), (186, 16)]:
            self.resize(cols, rows)
            frame = self.calendar_frame(b'', today)
            self.assert_fits(frame, cols, rows)
            self.assertIn(b'\x1b[1m\x1b[4m\x1b[7m', frame)
        target.unlink()
        self.assertNotIn('● saved'.encode(), self.calendar_frame(b'r', today))
        os.write(self.master, b'q')
        self.restored(0)
        self.assertFalse(self.log.exists())

    def test_calendar_jump_theme_help_and_missing_root(self):
        missing = self.home / 'unsaved'
        self.env['SP_PAGES'] = str(missing)
        self.start('yesterday', mode='-c')
        self.until(b'q quit')
        frame = self.calendar_frame(b'T', str(date.today()))
        self.assertIn(b'* today', frame)
        self.assertIn(b'38;5;30m', self.calendar_frame(b'\x14', str(date.today())))
        os.write(self.master, b'\x1bOP')
        self.assertIn(b'Previous / next day', self.until(b'q close'))
        os.write(self.master, b'G')
        self.assertIn(b'Theme: light', self.until(b'q close'))
        self.calendar_frame(b'?', str(date.today()))
        os.write(self.master, b'd2023-02-29\r')
        self.until(b'Invalid date')
        self.calendar_frame(b'\x1b', str(date.today()))
        self.calendar_frame(b'\x1b[200~e\rq\x1b[201~d2024-02-29\r', LATE)
        os.write(self.master, b'q')
        self.restored(0)
        self.assertFalse(missing.exists())
        self.assertFalse(self.log.exists())

    def test_calendar_cancel_and_choose_without_losing_position(self):
        self.start()
        self.until(b'q quit')
        self.top_row(b'f', 7)
        self.calendar_frame(b'c', LATE)
        self.calendar_frame(b'd2024-01-02\r', EARLY)
        self.top_row(b'\x1b', 7)
        self.calendar_frame(b'c', LATE)
        os.write(self.master, b'd2024-01-02\r\r')
        self.assertIn(b'2024-01-02 row 0', self.until(b'q quit'))
        self.top_row(b'l', 7)
        self.assertEqual(sum(body.startswith(LATE) for _, body in self.renders()), 1)
        os.write(self.master, b'\x1b')
        self.restored(0)

    def test_calendar_root_follows_notebook_and_guards_cold_edit(self):
        target = self.pages / f'{LATE}.md'
        target.write_text('slow pending')
        self.env['DELAY'] = '0.2'
        self.start(LATE, mode='-c')
        self.calendar_frame(b'', LATE)
        os.write(self.master, b'\rei')
        self.until(b'slow pending')
        os.write(self.master, b'h')
        self.until(b'2024-01-02 row 0')
        self.calendar_frame(b'\x1b', EARLY)
        os.write(self.master, b'\r')
        self.until(b'2024-01-02 row 0')
        self.calendar_frame(b'c', EARLY)
        os.write(self.master, b'\x1b')
        self.restored(0)
        self.assertEqual(target.read_text(), 'slow pending')

    def test_calendar_edit_returns_and_respects_blocked_days(self):
        target = self.home / 'outside'
        (self.pages / '2024-03-16.md').symlink_to(target)
        self.start('2024-03-15', mode='-c')
        self.calendar_frame(b'', '2024-03-15')
        self.assertIn(b'legacy', self.calendar_frame(b'e', '2024-03-15'))
        self.calendar_frame(b'l', '2024-03-16')
        self.assertIn(b'blocked', self.calendar_frame(b'i', '2024-03-16'))
        self.calendar_frame(b'le', '2024-03-17')
        saved = self.pages / '2024-03-17.md'
        self.assertFalse(saved.exists())
        for key in [b'i', b'e']:
            self.assertIn('● saved'.encode(), self.calendar_frame(key, '2024-03-17'))
        os.write(self.master, b'q')
        self.restored(0)
        self.assertEqual(saved.read_text(), 'Edited in terminal')
        self.assertFalse(target.exists())
        self.assertFalse((self.pages / '2024-03-15.md').exists())
        self.assertFalse(self.log.exists())

    def test_ui_preferences_persist_in_session_without_writes(self):
        store = self.home / '.sp'
        store.mkdir()
        config = store / 'ui.conf'
        data = b'# preferred display\r\nalign = center\r\ntheme = dark\r\n'
        config.write_bytes(data)
        os.mkfifo(store / 'config.toml')
        self.resize(120, 12)
        self.start(LATE)
        frame = self.until(b'q quit')
        self.assertIn(b'\x1b[1;19H', frame)
        self.assertIn(b'38;5;116m', frame)
        os.write(self.master, b'\x14c')
        self.assertIn(b'1;36m', self.until(b'q quit'))
        os.write(self.master, b'q')
        self.restored(0)
        self.assertEqual(config.read_bytes(), data)

    def test_ui_environment_overrides_and_monochrome(self):
        store = self.home / '.sp'
        store.mkdir()
        (store / 'ui.conf').write_text('align=center\ntheme=dark\n')
        self.env.update(SP_ALIGN='left', SP_THEME='light', NO_COLOR='')
        self.resize(120, 12)
        self.start(LATE, mode='-c')
        frame = self.calendar_frame(b'', LATE)
        self.assertIn(b'\x1b[1;3H', frame)
        self.assertNotIn(b'38;5;', frame)
        os.write(self.master, b'?')
        self.until(b'q close')
        os.write(self.master, b'G')
        self.assertIn(b'Theme: light', self.until(b'q close'))
        os.write(self.master, b'\x03')
        self.restored(0)

    def test_reading_column_and_themes(self):
        self.resize(120, 16)
        self.start()
        first = self.until(b'q quit')
        self.assert_fits(first, 120, 16)
        self.assertIn(b'sp / Notebook', first)
        self.assertIn(b'48%', first)
        self.assertEqual(self.renders()[0][0][4], '84')
        os.write(self.master, b'f')
        self.until(b'row 11')
        for style in [b'38;5;30m', b'38;5;116m', b'1;36m']:
            os.write(self.master, b'\x14')
            frame = self.until(b'q quit')
            self.assertIn(style, frame)
            self.assertIn(b'row 11', frame)
        self.resize(100, 16)
        frame = self.until(b'q quit')
        self.assert_fits(frame, 100, 16)
        self.assertIn(b'row 11', frame)
        self.assertEqual(sum(body.startswith(LATE) for _, body in self.renders()), 1)
        os.write(self.master, b'q')
        self.restored(0)

    def check_alignment(self, mode):
        self.env['SP_ALIGN'] = mode
        self.resize(186, 16)
        self.start()
        self.assert_fits(self.until(b'q quit'), 186, 16)
        for key, marker in [(b'?', b'q close'), (b'q', b'q quit'),
                            (b'd', b'Esc cancel'), (b'\x1b', b'q quit')]:
            os.write(self.master, key)
            self.assert_fits(self.until(marker), 186, 16)
        for cols in [109, 88, 52, 24, 186]:
            self.resize(cols, 16)
            self.assert_fits(self.until(b'q quit'), cols, 16)
        widths = [args[4] for args, body in self.renders() if body.startswith(LATE)]
        self.assertEqual(widths, ['84', '48', '20', '84'])
        os.write(self.master, b'q')
        self.restored(0)

    def test_explicit_left(self):
        self.check_alignment('left')

    def test_opt_in_center(self):
        self.check_alignment('center')

    def test_narrow_chrome_and_dialogs(self):
        self.resize(24, 6)
        self.start()
        frame = self.until(b'q quit')
        self.assert_fits(frame, 24, 6)
        self.assertIn(b'29 Feb 2024', frame)
        self.assertEqual(self.renders()[0][0][4], '20')
        for key, marker in [(b'f', b'q quit'), (b'?', b'q close'), (b'G', b'q close'),
                            (b'q', b'q quit'), (b'd', b'Esc cancel'), (b'1\r', b'Esc cancel')]:
            os.write(self.master, key)
            self.assert_fits(self.until(marker), 24, 6)
        os.write(self.master, b'\x03')
        self.restored(0)

    def test_cross_year_strip_and_monochrome(self):
        self.env['NO_COLOR'] = '1'
        (self.pages / '2023-12-31.md').write_text('prior year')
        self.start()
        frame = self.until(b'q quit')
        self.assertIn(b'31 Dec 2023', frame)
        self.assertIn(b'[29 Feb 2024]', frame)
        self.assertNotRegex(frame, rb'\x1b\[[\d;]*3[0-9][;m]')
        self.assertEqual(self.renders()[0][0][-2], 'never')
        os.write(self.master, b'q')
        self.restored(0)

    def test_navigation_resize_and_quit(self):
        before = {f.name: f.stat().st_mtime_ns for f in self.pages.iterdir()}
        self.start()
        frame = self.until(b'q quit')
        self.assertIn(b'2024-02-29 row 0', frame)
        self.assertIn(b'Thursday, 29 February 2024', frame)
        self.assertIn(b'[29 Feb]', frame)
        self.assertNotIn(b'2024-02-30', frame)
        args, page = self.renders()[0]
        self.assertEqual(args, ['--stdout', '--layout', 'terminal', '--width', '60', '--color', 'always', '-'])
        self.assertEqual(page, (self.pages / f'{LATE}.md').read_text())
        os.write(self.master, b'\x1b[200~eqh\x1b[201~jj')
        self.until(b'2024-02-29 row 9')
        os.write(self.master, b'k')
        self.until(b'\x1b[3;3H\x1b[1K2024-02-29 row 1\x1b[0m')
        self.wait_for_render(EARLY)
        self.assertEqual(sum(body.startswith(LATE) for _, body in self.renders()), 1)
        os.write(self.master, b'h')
        self.until(b'2024-01-02 row 0')
        os.write(self.master, b'l')
        frame = self.until(b'2024-02-29 row 8')
        self.assertNotIn(b'2024-02-29 row 0', frame)
        self.assertNotIn(b'\x1b[2J', frame)
        self.assertEqual(len(self.renders()), 2)
        self.resize(48, 14)
        self.until(b'2024-02-29 row 10')
        self.assertEqual(self.renders()[-1][0][4], '44')
        self.resize(48, 16)
        self.until(b'2024-02-29 row 12')
        self.assertEqual(sum(body.startswith(LATE) and args[4] == '44'
                             for args, body in self.renders()), 1)
        os.write(self.master, b'q')
        self.restored(0)
        self.assertEqual(before, {f.name: f.stat().st_mtime_ns for f in self.pages.iterdir()})

    def top_row(self, keys, row):
        os.write(self.master, keys)
        frame = self.until(b'q quit')
        self.assertIn(f'\x1b[3;3H\x1b[1K{LATE} row {row}\x1b[0m'.encode(), frame)

    def test_find_narrow_reflow_and_grapheme_backspace(self):
        self.env['NO_COLOR'] = '1'
        self.resize(24, 6)
        self.start()
        self.until(b'q quit')
        os.write(self.master, '/row e\u0301\x7f2\r'.encode())
        frame = self.until(b'1/6  n/N')
        self.assertIn(b'\x1b[7mrow 2', frame)
        self.assert_fits(frame, 24, 6)
        os.write(self.master, b'N')
        self.assert_fits(self.until(b'6/6  n/N'), 24, 6)
        os.write(self.master, b'b')
        self.until(b'6/6  n/N')
        self.resize(100, 12)
        frame = self.until(b'q quit')
        self.assertIn(b'row 0', frame)
        self.assertNotIn(b'\x1b[7m', frame)
        self.assertEqual([args[4] for args, page in self.renders() if page.startswith(LATE)],
                         ['20', '84'])
        os.write(self.master, b'q')
        self.restored(0)

    def test_find_on_missing_day_never_runs_query_as_commands(self):
        self.start('2024-02-15')
        self.until(b'q quit')
        os.write(self.master, b'/editq\r')
        self.until(b'No matches')
        os.write(self.master, b'\x1b')
        self.assertIn(b'No page for this day', self.until(b'q quit'))
        self.assertFalse((self.pages / '2024-02-15.md').exists())
        os.write(self.master, b'q')
        self.restored(0)

    def test_search_return_to_results_and_original_position(self):
        self.env['SP_ALIGN'] = 'center'
        self.resize(186, 12)
        self.start()
        self.until(b'q quit')
        os.write(self.master, b'f')
        self.assertIn(b'row 7', self.until(b'q quit'))
        os.write(self.master, b'\x10Row 0')
        self.assert_fits(self.until(b'Enter find'), 186, 12)
        os.write(self.master, b'\r')
        frame = self.until(b'Enter open')
        self.assert_fits(frame, 186, 12)
        self.assertIn(b'> 2024-02-29:1', frame)
        os.write(self.master, b'\x1b[B')
        self.assertIn(b'> 2024-01-02:1', self.until(b'Enter open'))
        os.write(self.master, b'\r')
        frame = self.until(b'q quit')
        self.assertIn(b'2024-01-02 row 0', frame)
        self.assertIn(b'Esc results', frame)
        os.write(self.master, b'/row 22\r')
        self.until(b'1/1  n/N')
        os.write(self.master, b'\x1b')
        self.until(b'q quit')
        os.write(self.master, b'\x1b')
        self.assertIn(b'> 2024-01-02:1', self.until(b'Enter open'))
        os.write(self.master, b'\x1b[A\r')
        self.assertIn(b'2024-02-29 row 7', self.until(b'q quit'))
        os.write(self.master, b'G')
        self.until(b'100%')
        os.write(self.master, b'\x1b')
        self.assertIn(b'> 2024-02-29:1', self.until(b'Enter open'))
        os.write(self.master, b'\x1b')
        self.assertIn(b'2024-02-29 row 7', self.until(b'q quit'))
        os.write(self.master, b'q')
        self.restored(0)

    def test_search_keeps_fitting_snippet_and_marks_clipped_text(self):
        line = 'Remember to stop at the harbour café.'
        (self.pages / f'{LATE}.md').write_text(line)
        self.resize(76, 12)
        self.start()
        self.until(b'q quit')
        os.write(self.master, '\x10café\r'.encode())
        frame = self.until(b'Enter open')
        self.assertIn(line.encode(), frame)
        self.assert_fits(frame, 76, 12)
        self.resize(24, 6)
        frame = self.until(b'Enter open')
        self.assertIn('…the harbour café.'.encode(), frame)
        self.assert_fits(frame, 24, 6)
        os.write(self.master, b'\x03')
        self.restored(0)

    def test_search_snapshot_narrow_and_transient(self):
        self.resize(24, 6)
        self.start('2024-02-15')
        self.until(b'q quit')
        os.write(self.master, b'\x10\x1b[200~qq\r\x1b[201~cat')
        self.assert_fits(self.until(b'Enter find'), 24, 6)
        target = self.pages / f'{LATE}.md'
        target.write_text('before ' * 60 + 'Cat!\n')
        os.write(self.master, b'\r')
        frame = self.until(b'Enter open')
        self.assertIn(b'Cat', frame)
        self.assert_fits(frame, 24, 6)
        target.write_text('changed')
        os.write(self.master, b'\x1b[B')
        self.assertIn(b'Cat', self.until(b'Enter open'))
        os.write(self.master, b'\x10cat\r')
        self.assert_fits(self.until(b'No matches'), 24, 6)
        os.write(self.master, b'\x1b')
        self.assertIn(b'15 Feb 2024', self.until(b'q quit'))
        self.assertFalse((self.pages / '2024-02-15.md').exists())
        os.write(self.master, b'q')
        self.restored(0)

    def test_find_wraps_preserves_ansi_and_restores_position(self):
        target = self.pages / f'{LATE}.md'
        line = '\x1b[34mCaf\x1b[0mé\x1b[32m rest\x1b[0m\n'
        target.write_text(line + 'filler\n' * 23 + line)
        self.start()
        self.until(b'q quit')
        os.write(self.master, b'f')
        self.assertIn(b'filler', self.until(b'q quit'))
        os.write(self.master, b'/\x1b[200~qh\r\x1b[201~caF\xc3')
        self.until(b'Enter find')
        os.write(self.master, b'\xa9x\x7f\r')
        frame = self.until(b'2/2  n/N')
        self.assertIn(b'\x1b[7mCaf\x1b[0m\x1b[7m', frame)
        self.assertIn(b'\x1b[32m rest', frame)
        os.write(self.master, b'n')
        self.until(b'1/2  n/N')
        os.write(self.master, b'N')
        self.until(b'2/2  n/N')
        os.write(self.master, b'/34m\r')
        self.until(b'No matches')
        os.write(self.master, b'\x1b')
        restored = self.until(b'q quit')
        self.assertIn(b'60%', restored)
        self.assertNotIn(b'\x1b[7m', restored)
        self.assertEqual(sum(body.startswith('\x1b[34m') for _, body in self.renders()), 1)
        os.write(self.master, b'q')
        self.restored(0)

    def test_pager_on_rendered_rows(self):
        self.start()
        self.until(b'q quit')
        for keys, row in [(b'f', 7), (b' ', 14), (b'\x06', 17), (b'b', 10),
                          (b'\x02', 3), (b'\x1b[5~', 0), (b'\x04', 4), (b'\x15', 0),
                          (b'G', 17), (b'g', 0), (b'\x1bOF', 17), (b'\x1b[H', 0),
                          (b'\x1b[4~', 17), (b'\x1b[1~', 0)]:
            self.top_row(keys, row)
        for part in [b'\x1b', b'[', b'6']:
            os.write(self.master, part)
            time.sleep(.005)
        self.top_row(b'~', 7)
        self.top_row(b'\x1b[200~gGfq\x1b[201~j', 8)
        os.write(self.master, b'h')
        self.until(b'2024-01-02 row 0')
        self.top_row(b'l', 8)
        self.assertEqual(sum(body.startswith(LATE) for _, body in self.renders()), 1)
        os.write(self.master, b'q')
        self.restored(0)

    def test_empty_day_and_return_without_renderer(self):
        (self.pages / f'{EARLY}.md').write_bytes(b'')
        self.start()
        self.until(b'q quit')
        for _ in range(2):
            os.write(self.master, b'h')
            self.until(b'This note is empty.')
            os.write(self.master, b'l')
            self.until(b'2024-02-29 row 0')
        self.assertEqual(len(self.renders()), 1)
        os.write(self.master, b'q')
        self.restored(0)

    def test_changed_during_prefetch_and_after_paint(self):
        target = self.pages / f'{EARLY}.md'
        target.write_text('slow old body')
        self.start()
        self.until(b'q quit')
        self.wait_for_render('slow old')
        stamp = target.stat().st_mtime_ns
        replacement = self.home / 'replacement'
        replacement.write_text('fast new body')
        os.utime(replacement, ns=(stamp, stamp))
        replacement.replace(target)
        os.write(self.master, b'h')
        self.assertNotIn(b'old body', self.until(b'fast new body'))
        os.write(self.master, b'l')
        self.until(b'2024-02-29 row 0')
        target.write_text('edit new body')
        os.utime(target, ns=(stamp, stamp))
        os.write(self.master, b'h')
        self.assertNotIn(b'fast new body', self.until(b'edit new body'))
        os.write(self.master, b'q')
        self.restored(0)

    def test_input_supersedes_slow_render(self):
        target = self.pages / f'{EARLY}.md'
        target.write_text('slow pending')
        self.env['DELAY'] = '8'
        self.start()
        self.until(b'q quit')
        self.wait_for_render('slow pending')
        os.write(self.master, b'h')
        self.until(b'[2 Jan]')
        os.write(self.master, b'el')
        self.until(b'2024-02-29 row 0')
        os.write(self.master, b'q')
        self.restored(0)
        self.assertEqual(target.read_text(), 'slow pending')

    def test_failed_speculation_does_not_close_current_page(self):
        (self.pages / f'{EARLY}.md').write_text('broken neighbor')
        self.start()
        self.until(b'q quit')
        self.wait_for_render('broken neighbor')
        os.write(self.master, b'j')
        self.until(b'2024-02-29 row 8')
        os.write(self.master, b'h')
        self.restored(1)

    def test_help_is_scrollable_and_modal(self):
        self.start()
        self.until(b'q quit')
        self.top_row(b'f', 7)
        os.write(self.master, b'?')
        self.assertIn(b'Help', self.until(b'q close'))
        os.write(self.master, b'\x1b[200~qiG\x1b[201~heG')
        self.assertIn(b'q / Ctrl+C', self.until(b'q close'))
        os.write(self.master, b'\x1b[5~')
        frame = self.until(b'q close')
        self.assertIn(b'PgDn f Space Ctrl+F'.ljust(23) + b'Page down', frame)
        self.assertIn(b'PgUp b Ctrl+B'.ljust(23) + b'Page up', frame)
        self.top_row(b'q', 7)
        for close in [b'\x1b', b'?', b'\x1bOP']:
            os.write(self.master, b'\x1bO')
            time.sleep(.005)
            os.write(self.master, b'P')
            self.until(b'q close')
            self.top_row(close, 7)
        os.write(self.master, b'\x7f')
        self.restored(0)

    def templates(self, *names):
        folder = self.home / '.sp' / 'templates'
        folder.mkdir(parents=True, exist_ok=True)
        for name in names:
            (folder / f'{name}.md').write_bytes(b'\n    body  \r\n{{date}}\n\n')
        return folder

    def picker(self, key=b'a'):
        if key:
            os.write(self.master, key)
        return self.until(b'Enter save then edit')

    def test_lazy_templates_empty_scroll_cancel_and_no_implicit_mark(self):
        self.start('2024-03-01')
        self.until(b'q quit')
        os.write(self.master, b'a')
        self.assertIn(b'~/.sp/templates/', self.until(b'Esc back'))
        self.assertFalse((self.home / '.sp').exists())
        os.write(self.master, b'\x1b')
        self.until(b'q quit')
        folder = self.templates(*(f'Item {i:02} 日本語 long title' for i in range(16)))
        (folder / '.hidden.md').touch()
        (folder / 'nested').mkdir()
        (folder / 'nested' / 'ignored.md').touch()
        self.assertIn(b'> [ ] Item 00', self.picker())
        frame = self.picker(b'\x1b[200~ \rj\x1b[201~\r')
        self.assertIn(b'0 marked', frame)
        self.assertIn(b'> [ ] Item 00', frame)
        self.assertIn(b'> [ ] Item 15', self.picker(b'G'))
        self.assertIn(b'> [x] Item 15', self.picker(b' '))
        self.assertIn(b'> [ ] Item 14', self.picker(b'\x1b[A'))
        for cols in [24, 34, 45, 46, 47, 48, 53, 60, 120]:
            self.resize(cols, 6)
            frame = self.picker(b'')
            self.assert_fits(frame, cols, 6)
            self.assertIn(b'Space mark', frame)
            self.assertIn(b'Esc back', frame)
        os.write(self.master, b'\x1b')
        self.until(b'q quit')
        os.write(self.master, b'q')
        self.restored(0)
        self.assertFalse(list(self.pages.glob('*2024-03-01*')))
        self.assertFalse((self.home / '.sp' / 'drafts').exists())

    def test_templates_save_in_order_after_latest_then_fresh_edit_and_repeat(self):
        target = self.pages / f'{LATE}.md'
        original = '🪶 existing  \r\n'.encode()
        target.write_bytes(original)
        self.templates('Zed', 'Alpha', 'Skipped')
        self.tool('mdv', r"import sys; sys.stdout.write(sys.stdin.read().replace('\r\n', '\n'))")
        self.tool('editor', '''
import fcntl, os, sys, termios
from pathlib import Path
assert termios.tcgetattr(0)[3] & termios.ICANON
draft = Path(sys.argv[1])
live = Path(os.environ['SP_PAGES']) / draft.name
assert draft != live and draft.read_bytes() == live.read_bytes()
with (live.parent / ('.' + draft.name + '.lock')).open('rb') as guard:
    fcntl.flock(guard, fcntl.LOCK_EX | fcntl.LOCK_NB)
draft.write_bytes(draft.read_bytes() + b'editor result')
''')
        self.start(LATE)
        self.until(b'q quit')
        self.assertIn(b'> [ ] Alpha', self.picker())
        self.assertIn(b'2 marked', self.picker(b'G g '))
        self.assertEqual(target.read_bytes(), original)
        subprocess.run([SP, 'append', LATE, '--section', 'Work', '--', 'new'], cwd=self.home,
                       env=self.env, check=True, timeout=5)
        latest = target.read_bytes()
        os.write(self.master, b'\r')
        self.assertIn(b'1049l', self.until(b'q quit'))
        section = b'## Alpha\n\n    body  \r\n{{date}}\n'
        expected = latest + b'\n' + section + b'\n' + section.replace(b'Alpha', b'Zed') + b'editor result'
        self.assertEqual(target.read_bytes(), expected)
        self.picker()
        os.write(self.master, b' \r')
        self.until(b'q quit')
        self.assertEqual(target.read_bytes(), expected + b'\n\n' + section + b'editor result')
        os.write(self.master, b'q')
        self.restored(0)

    def test_calendar_templates_missing_day_and_return_to_cursor(self):
        self.templates('Work')
        self.tool('editor', 'pass')
        self.start(LATE, mode='-c')
        self.calendar_frame(b'', LATE)
        self.calendar_frame(b'l', '2024-03-01')
        frame = self.picker()
        self.assertIn(b'sp / Calendar', frame)
        self.assertIn(b'2024-03-01', frame)
        self.assertIn('● saved'.encode(), self.calendar_frame(b' \r', '2024-03-01'))
        self.assertTrue((self.pages / '2024-03-01.md').read_bytes().startswith(b'## Work\n\n'))
        os.write(self.master, b'q')
        self.restored(0)

    def test_template_deletion_conflict_no_resurrection(self):
        self.templates('Work')
        self.start(LATE)
        self.until(b'q quit')
        self.picker()
        target = self.pages / f'{LATE}.md'
        target.unlink()
        os.write(self.master, b' \r')
        self.assertIn(b'conflict', self.restored(3))
        self.assertFalse(target.exists())

    def test_template_validation_before_any_publication(self):
        folder = self.templates('Alpha', 'Zed')
        target = self.pages / f'{LATE}.md'
        original = target.read_bytes()
        (folder / 'linked.md').symlink_to(target)
        (folder / 'secret\x1b[31m.md').touch()
        os.mkfifo(folder / 'pipe.md')
        last = folder / 'Zed.md'
        self.start(LATE)
        self.until(b'q quit')
        for bad in [b'\xff', b' ', b'\x00', b'x' * (1024 * 1024 + 1), b'changed', b'world writable']:
            last.write_bytes(bad)
            last.chmod(0o666 if bad == b'world writable' else 0o600)
            frame = self.picker()
            self.assertNotIn(b'secret', frame)
            self.assertNotIn(b'linked', frame)
            self.assertNotIn(b'pipe', frame)
            if bad == b'changed':
                last.write_text('replacement')
            self.assertIn(b'Check files', self.picker(b' j \r'))
            self.assertEqual(target.read_bytes(), original)
            self.assertFalse((self.pages / f'.{LATE}.md.lock').exists())
            os.write(self.master, b'\x1b')
            self.until(b'q quit')
        os.write(self.master, b'q')
        self.restored(0)

    def test_template_privacy_and_draft_guards_on_custom_pages(self):
        folder = self.templates('PrivateName')
        marker = folder.parent / 'privacy.json'
        marker.symlink_to('absent')
        self.start('2024-03-01', mode='-c')
        self.until(b'q quit')
        os.write(self.master, b'a')
        frame = self.until(b'Esc back')
        self.assertNotIn(b'PrivateName', frame)
        self.assertIn(b'Blocked', frame)
        os.write(self.master, b'\x1b')
        self.until(b'q quit')
        marker.unlink()
        self.picker()
        (folder.parent / 'drafts').symlink_to(self.pages)
        os.write(self.master, b' \r')
        self.restored(1)
        self.assertFalse(list(self.pages.glob('*2024-03-01*')))

    def test_editor_failure_after_template_commit_is_explicit(self):
        self.templates('Work')
        self.tool('editor', 'raise SystemExit(23)')
        self.start('2024-03-01')
        self.until(b'q quit')
        self.picker()
        os.write(self.master, b' \r')
        self.assertIn(b'templates already saved', self.restored(23))
        self.assertTrue((self.pages / '2024-03-01.md').read_bytes().startswith(b'## Work\n\n'))

    def test_notebook_conflict_restores_terminal_before_diagnostic(self):
        target = self.pages / f'{LATE}.md'
        original = target.read_bytes()
        self.tool('editor', '''
import os, sys, termios
from pathlib import Path
assert termios.tcgetattr(0)[3] & termios.ICANON
file = Path(sys.argv[1])
file.write_text('private candidate')
(Path(os.environ['SP_PAGES']) / file.name).write_text('external change')
''')
        self.start()
        self.until(b'q quit')
        os.write(self.master, b'e')
        output = self.restored(3)
        self.assertLess(output.index(b'\x1b[?1049l'), output.index(b'conflict'))
        self.assertIn(b'base.md', output)
        self.assertNotIn(b'private candidate', output)
        self.assertEqual(target.read_text(), 'external change')
        folder, = (self.home / '.sp' / 'drafts').iterdir()
        self.assertEqual((folder / 'base.md').read_bytes(), original)
        self.assertEqual((folder / target.name).read_text(), 'private candidate')

    def test_calendar_failed_edit_retains_missing_baseline(self):
        self.tool('editor', '''
import sys
from pathlib import Path
Path(sys.argv[1]).write_text('unsaved draft')
sys.exit(23)
''')
        self.start('2024-03-01', mode='-c')
        self.until(b'q quit')
        os.write(self.master, b'i')
        output = self.restored(23)
        self.assertIn(b'editor exited 23', output)
        self.assertIn(b'base.absent', output)
        self.assertNotIn(b'unsaved draft', output)
        self.assertFalse((self.pages / '2024-03-01.md').exists())
        folder, = (self.home / '.sp' / 'drafts').iterdir()
        self.assertEqual((folder / '2024-03-01.md').read_text(), 'unsaved draft')

    def test_edit_aliases_and_escape(self):
        self.start()
        self.until(b'q quit')
        for key in [b'i', b'\r']:
            os.write(self.master, key)
            self.until(b'Edited in terminal')
        os.write(self.master, b'\x1b')
        self.restored(0)

    def test_empty_root_and_transient_date(self):
        missing = self.home / 'new pages'
        self.env['SP_PAGES'] = str(missing)
        self.start()
        self.assertIn(date.today().strftime('%-d %B %Y').encode(), self.until(b'No page for this day'))
        os.write(self.master, b'd2020-02-29\r')
        self.assertIn(b'29 February 2020', self.until(b'No page for this day'))
        os.write(self.master, b't')
        self.assertIn(date.today().strftime('%-d %B %Y').encode(), self.until(b'No page for this day'))
        os.write(self.master, b'q')
        self.restored(0)
        self.assertFalse(missing.exists())
        self.assertFalse(self.log.exists())

    def test_relative_start_and_strict_jump(self):
        self.start('today')
        self.assertIn(date.today().strftime('%-d %B %Y').encode(), self.until(b'No page for this day'))
        os.write(self.master, b'dtomorrow\r')
        self.until(b'Invalid date')
        os.write(self.master, b'\x1b')
        self.until(b'No page for this day')
        os.write(self.master, b'q')
        self.restored(0)

    def test_date_prompt_and_saved_edges(self):
        self.start('2024-01-19')
        self.until(b'No page for this day')
        os.write(self.master, b'h')
        self.until(b'2024-01-02 row 0')
        os.write(self.master, b'd2024-02-30\r')
        self.until(b'Invalid date')
        os.write(self.master, b'\x1b')
        self.until(b'2024-01-02 row 0')
        os.write(self.master, b'd2024-01-18\x7f9\r')
        self.assertIn(b'19 January 2024', self.until(b'No page for this day'))
        os.write(self.master, b'l')
        self.until(b'2024-02-29 row 0')
        os.write(self.master, b'T')
        self.until(b'No page for this day')
        os.write(self.master, b'H')
        self.until(b'2024-01-02 row 0')
        self.top_row(b'L', 0)
        os.write(self.master, b'q')
        self.restored(0)
        self.assertFalse((self.pages / '2024-01-19.md').exists())

    def test_cached_day_survives_temporary_index_shift(self):
        self.start()
        self.until(b'q quit')
        self.top_row(b'f', 7)
        os.write(self.master, b'd2024-01-19\r')
        self.until(b'No page for this day')
        self.top_row(b'l', 7)
        self.assertEqual(sum(body.startswith(LATE) for _, body in self.renders()), 1)
        os.write(self.master, b'q')
        self.restored(0)

    def test_refresh_follows_dates_not_indices(self):
        self.start()
        self.until(b'q quit')
        self.top_row(b'f', 7)
        (self.pages / '2023-12-30.md').write_text('new earliest')
        self.top_row(b'r', 7)
        os.write(self.master, b'H')
        self.until(b'new earliest')
        self.top_row(b'L', 7)
        (self.pages / f'{LATE}.md').unlink()
        os.write(self.master, b'r')
        self.assertIn(b'29 February 2024', self.until(b'No page for this day'))
        os.write(self.master, b'q')
        self.restored(0)

    def test_legacy_and_symlinks_stay_blocked(self):
        target = self.home / 'outside'
        link = self.pages / '2024-03-16.md'
        link.symlink_to(target)
        self.start('2024-03-15')
        self.until(b'Legacy JSON')
        os.write(self.master, b'eid2024-03-16\r')
        self.until(b'Not a regular page')
        os.write(self.master, b'ei\rH')
        self.until(b'2024-01-02 row 0')
        os.write(self.master, b'q')
        self.restored(0)
        self.assertFalse((self.pages / '2024-03-15.md').exists())
        self.assertFalse(target.exists())

    def test_edit_new_page_refreshes_saved_days(self):
        self.start('2024-02-01')
        self.until(b'No page for this day')
        os.write(self.master, b'e')
        self.until(b'Edited in terminal')
        os.write(self.master, b'h')
        self.until(b'2024-01-02 row 0')
        os.write(self.master, b'l')
        self.until(b'Edited in terminal')
        os.write(self.master, b'q')
        self.restored(0)

    def test_edit_returns_to_selected_date(self):
        self.start(EARLY)
        self.until(b'2024-01-02 row 0')
        os.write(self.master, b'e')
        frame = self.until(b'Edited in terminal')
        self.assertIn(b'2 January 2024', frame)
        os.write(self.master, b'q')
        self.restored(0)

    def test_renderer_failure_restores_terminal(self):
        self.env['FAIL'] = '1'
        self.start()
        self.restored(1)

    def test_control_sequences_are_not_forwarded(self):
        (self.pages / f'{LATE}.md').write_text('\x1b]52;c;disallowed\x07')
        self.start()
        self.assertNotIn(b'disallowed', self.restored(1))


if __name__ == '__main__':
    unittest.main()

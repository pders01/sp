"""Offline, one-way copy of current Go v3 page text. No config or HOME defaults."""

import argparse
import calendar
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import stat
import sys
from contextlib import contextmanager


LIMIT = 16 << 20
PAGE = {'version', 'date', 'content', 'created', 'modified', 'applied_templates', 'contributions'}
CONTRIBUTION = {'id', 'date', 'source', 'section', 'bullets', 'created'}


class Blocked(Exception):
    """Only fixed diagnostics, never exception strings from files or JSON."""


def require(ok, reason='invalid v3 page'):
    if not ok:
        raise Blocked(reason)


def valid_date(value):
    if not re.fullmatch(r'[0-9]{4}-[0-9]{2}-[0-9]{2}', value):
        return False
    year, month, day = map(int, value.split('-'))
    return 1 <= month <= 12 and 1 <= day <= calendar.monthrange(year, month)[1]


def unique_fields(pairs):
    fields = dict(pairs)
    require(len(fields) == len(pairs), 'duplicate JSON field')
    return fields


def strings(items):
    return isinstance(items, list) and all(isinstance(s, str) for s in items)


def timestamp(value):
    match = isinstance(value, str) and re.fullmatch(
        r'(.{10})T(?:[01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](?:\.[0-9]{1,9})?'
        r'(?:Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])', value)
    return match and valid_date(match[1])


def decode(raw, date):
    try:
        page = json.loads(raw.decode('utf-8'), object_pairs_hook=unique_fields)
        require(isinstance(page, dict) and page.keys() <= PAGE, 'unknown or private page format')
        require(type(page.get('version')) is int and page['version'] == 3, 'expected version 3')
        require(page.get('date') == date and isinstance(page.get('content'), str))
        require(strings(page.get('applied_templates', [])))
        for key in ('created', 'modified'):
            require(key not in page or timestamp(page[key]))
        history = page.get('contributions', [])
        require(isinstance(history, list))
        for record in history:
            require(isinstance(record, dict) and record.keys() <= CONTRIBUTION)
            require(record.get('date') == date and strings(record.get('bullets')) and record['bullets'])
            require(all(isinstance(record.get(k), str) and record[k] for k in ('id', 'source', 'section')))
            require('created' not in record or timestamp(record['created']))
        # Reject unpaired escapes even in discarded metadata. Never replay it.
        json.dumps(page, ensure_ascii=False, allow_nan=False).encode('utf-8')
        return page['content'].encode('utf-8')
    except (ValueError, RecursionError):
        raise Blocked('invalid JSON or Unicode') from None


def entry(path):
    try:
        return path.lstat()
    except FileNotFoundError:
        return None


def owned(st):
    return st.st_uid == os.geteuid() and not st.st_mode & 0o022


def directory(path):
    st = entry(path)
    require(st and stat.S_ISDIR(st.st_mode) and owned(st), 'unsafe or missing directory')
    return st.st_dev, st.st_ino


def revision(st):
    return st.st_dev, st.st_ino, st.st_size, st.st_mtime_ns, st.st_ctime_ns


def read(path):
    st = entry(path)
    require(st and stat.S_ISREG(st.st_mode) and st.st_nlink == 1 and owned(st), 'unsafe or missing file')
    require(st.st_size <= LIMIT, 'file exceeds 16 MiB')
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), 'rb') as f:
        before = revision(st)
        require(revision(os.fstat(f.fileno())) == before, 'file changed')
        data = f.read(LIMIT + 1)
        require(len(data) == st.st_size and revision(path.lstat()) == before, 'file changed')
    return data, (before, hashlib.sha256(data).digest())


def check_store(src, dst, roots):
    require(directory(src) == roots[0], 'source changed')
    actual = directory(dst) if entry(dst) else None
    require(actual == roots[1] and actual != roots[0], 'destination changed or same as source')
    for folder in (src, dst):
        if folder.name.casefold() == 'pages':
            if folder.parent.name.casefold() == '.sp':
                directory(folder.parent)
            require(not entry(folder.parent / 'privacy.json'), 'privacy marker')
        require(not entry(folder / 'privacy.json'), 'privacy marker')


def inspect(src, dst, date):
    raw, source = read(src / f'{date}.json')
    content = decode(raw, date)
    require(not entry(dst / f'{date}.json'), 'destination JSON')
    if dst.name.casefold() == 'pages' and not os.path.samestat(src.stat(), dst.parent.stat()):
        require(not entry(dst.parent / f'{date}.json'), 'parent JSON')
    path = dst / f'{date}.md'
    current = None
    if entry(path):
        data, current = read(path)
        require(data == content, 'conflict')
    return content, (source, current)


@contextmanager
def staging(folder, content):
    # Pin cleanup to the opened directory and our own exclusive file.
    name = f'.sp-import-{secrets.token_hex(12)}.tmp'
    fd = os.open(name, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600, dir_fd=folder)
    with os.fdopen(fd, 'wb') as f:
        try:
            os.fchmod(fd, 0o600)
            f.write(content)
            f.flush()
            staged = revision(os.fstat(fd))
            os.fsync(fd)
            yield name, staged
        finally:
            st = os.stat(name, dir_fd=folder, follow_symlinks=False)
            require(os.path.samestat(st, os.fstat(fd)), 'staging name changed')
            os.unlink(name, dir_fd=folder)


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def migrate(src, dst, write):
    plan = {}
    blocked = published = unchanged = 0
    date = 'store'
    try:
        require('..' not in src.parts + dst.parts and src.name and dst.name, 'unsafe directory path')
        roots = (directory(src), directory(dst) if entry(dst) else None)
        check_store(src, dst, roots)
        require(stat.S_ISDIR(dst.parent.lstat().st_mode), 'unsafe destination parent')
        for name in sorted(os.listdir(src)):
            if not name.lower().endswith('.json') or re.fullmatch(r'\.sp-buffer-recovery-[0-9a-f]{64}\.json', name):
                continue
            if not name.endswith('.json') or not valid_date(name[:-5]):
                print('blocked: unrecognized JSON filename', file=sys.stderr)
                blocked += 1
                continue
            date = name[:-5]
            try:
                _, plan[date] = inspect(src, dst, date)
                same = plan[date][1] is not None
                unchanged += same
                print(date, 'unchanged' if same else 'would create')
            except (Blocked, OSError) as exc:
                blocked += 1
                print(date, 'blocked:', exc if isinstance(exc, Blocked) else 'read failed', file=sys.stderr)
        if len(plan) > unchanged:
            parent = dst if roots[1] else dst.parent
            require(os.access(parent, os.W_OK | os.X_OK), 'destination not writable')
        print(f'preflight: create={len(plan) - unchanged} unchanged={unchanged} blocked={blocked}')
        if blocked or not write or not plan:
            return int(bool(blocked))

        date = 'store'
        check_store(src, dst, roots)
        if roots[1] is None:
            dst.mkdir(mode=0o700)
            roots = (roots[0], directory(dst))
            sync_dir(dst.parent)
        folder = os.open(dst, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        try:
            require(os.path.samestat(dst.lstat(), os.fstat(folder)), 'destination changed')
            for date, expected in plan.items():
                check_store(src, dst, roots)
                content, now = inspect(src, dst, date)
                require(now == expected, 'changed since preflight')
                if expected[1] is not None:
                    continue
                with staging(folder, content) as (stage, staged):
                    check_store(src, dst, roots)
                    require(inspect(src, dst, date)[1] == expected, 'changed while staging')
                    named = os.stat(stage, dir_fd=folder, follow_symlinks=False)
                    require(named.st_nlink == 1 and revision(named) == staged, 'staging file changed')
                    os.link(stage, f'{date}.md', src_dir_fd=folder, dst_dir_fd=folder, follow_symlinks=False)
                    published += 1
                os.fsync(folder)
                check_store(src, dst, roots)
                _, (source, current) = inspect(src, dst, date)
                require(source == expected[0] and current, 'verification failed')
                print(date, 'verified')
        finally:
            os.close(folder)
    except (Blocked, OSError) as exc:
        print(date, 'blocked:', exc if isinstance(exc, Blocked) else 'filesystem error', file=sys.stderr)
        if write:
            print(f'stopped: published={published}; check for partial results and verify before retrying', file=sys.stderr)
        return 1
    print(f'published={published} unchanged={unchanged}')
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument('source', metavar='SOURCE')
    parser.add_argument('dest', metavar='DEST')
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument('--dry-run', action='store_true', help='preflight only (default)')
    mode.add_argument('--write', action='store_true', help='publish missing Markdown after successful preflight')
    args = parser.parse_args()
    if not args.source or not args.dest:
        parser.error('explicit source and destination directories required')
    return migrate(Path(args.source).absolute(), Path(args.dest).absolute(), args.write)


if __name__ == '__main__':
    sys.exit(main())

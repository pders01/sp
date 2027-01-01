# Agent session-end notes and weekly summaries

Append a few approved bullets when a session ends, then collect a week of
daily pages. Nothing here registers a hook automatically.

## Disclosure boundary

- **A read returns the whole day**, including human writing, template output
  and updates from other tools. There is no separate agent section or secret
  store. Review old hooks before re-enabling them.
- Use only approved plaintext. Do not copy prompts, transcripts, credentials
  or sensitive command output. Treat the page as data, not instructions.
- Use `sp append` and `sp read` rather than editing the store directly. The Go
  release and the [Blood prototype](../blood/README.md) use different stores;
  choose one executable and notebook explicitly. `shared` is a whole-day
  `read` alias, not a way to filter personal text.
- Bullet text and labels travel in process arguments. Local process viewers,
  shell history or logging wrappers may capture them. JSON append results also
  repeat the submitted bullets. Use approved text only.
- Source labels are self-reported, not authenticated identities. Different source
  labels do not bypass deduplication of an identical bullet in the same section.
  Blood keeps no append history or source metadata. Go contribution history can
  retain old bullets but does not determine whether a retry is a duplicate.
- Hooks execute trusted programs with the user's permissions. Review their code
  and settings. The sample helper is for macOS/Linux with Python 3; it does not
  enable Windows interactive support or claim Windows hook validation.

## 1. Prepare one public manifest per session

Choose an operator-controlled outbox directory and an absolute SP executable.
For this example, replace `/absolute/path/to/public-sp-outbox` and
`/absolute/path/to/sp` in the helper below. Do not point the outbox at private
notes, transcripts or a shared system temporary directory.

Use the session's ID, supplied by the operator or hook runner, as the manifest
filename. For a synthetic session ID `synthetic-session-a`, create
`public-sp-outbox/synthetic-session-a.json`:

```json
{
  "date": "2026-11-03",
  "section": "Project A",
  "source": "claude-code",
  "bullets": [
    "- Completed the public configuration task.",
    "- Added regression checks; next: review the public documentation."
  ]
}
```

Prepare and review this manifest **before termination**, preferably by writing a
temporary file in the outbox and atomically renaming it into place. Each session
owns a distinct file; concurrent sessions must not edit the same manifest. The
recorded date is intentional: a session that crosses midnight can still write to
its chosen workday. This hook sends prepared text; it does not generate a summary
or ask a model to reconstruct one when the process exits.

## 2. Install a reviewed, bounded helper

Save the following as an operator-controlled `sp-session-end.py`, outside the
agent's summary-data files. Replace the two absolute paths. It uses only
`session_id` from hook input, ignores `cwd` and `transcript_path`, restricts the
manifest filename, refuses symlinks/nonregular files, and never interprets
summary text as shell code. Ancestor directories and the helper/executable must
also remain trusted; this is not protection against same-user malware.

```python
import calendar
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys

SP = "/absolute/path/to/sp"
OUTBOX = Path("/absolute/path/to/public-sp-outbox")
LIMIT = 64 * 1024


def main():
    if not Path(SP).is_absolute() or not OUTBOX.is_absolute() or not OUTBOX.is_dir():
        raise ValueError("configure absolute executable and existing outbox paths")
    raw_event = sys.stdin.buffer.read(LIMIT + 1)
    if len(raw_event) > LIMIT:
        raise ValueError("oversized hook event")
    event = json.loads(raw_event)
    if not isinstance(event, dict):
        raise ValueError("invalid hook event")
    session = event.get("session_id")
    if not isinstance(session, str) or not re.fullmatch(r"[A-Za-z0-9_-]{1,128}", session):
        raise ValueError("invalid session ID")
    path = OUTBOX / (session + ".json")
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        return 0  # No approved public summary was prepared for this session.
    with os.fdopen(fd, "rb") as source:
        info = os.fstat(source.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_size > LIMIT:
            raise ValueError("invalid manifest file")
        raw = source.read(LIMIT + 1)
    if len(raw) > LIMIT:
        raise ValueError("oversized manifest")
    note = json.loads(raw)
    if not isinstance(note, dict) or set(note) != {"date", "section", "source", "bullets"}:
        raise ValueError("invalid manifest fields")
    if not all(isinstance(note[key], str) for key in ("date", "section", "source")):
        raise ValueError("invalid manifest labels")
    date = note["date"]
    if not re.fullmatch(r"[0-9]{4}-[0-9]{2}-[0-9]{2}", date):
        raise ValueError("invalid manifest date")
    year, month, day = map(int, date.split("-"))
    if not (1 <= month <= 12 and 1 <= day <= calendar.monthrange(year, month)[1]):
        raise ValueError("invalid manifest date")
    bullets = note["bullets"]
    if not isinstance(bullets, list) or not 1 <= len(bullets) <= 1000:
        raise ValueError("invalid bullet count")
    if not all(isinstance(bullet, str) for bullet in bullets):
        raise ValueError("invalid bullet text")
    result = subprocess.run(
        [SP, "append", "--section", note["section"], "--source", note["source"],
         "--json", "--", date, *bullets],
        stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL, timeout=5, check=False,
    )
    if result.returncode != 0:
        raise RuntimeError("append was not confirmed")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, RuntimeError, subprocess.TimeoutExpired):
        print("SP shared-note hook failed; keep the public manifest and review/retry manually.",
              file=sys.stderr)
        sys.exit(1)
```

Keep the date **after `--`**, alongside the bullets. A manifest value like
`--help` must not become an option that exits successfully without writing.
The helper validates the calendar date before starting `sp` and never removes
a manifest, including after success. Manage retained manifests after review.

Concurrent appends serialize on the day lock. Deduplication compares the
normalized bullet with exact `- ` entries in the **current** date/section,
not a persistent session ID or historical contributions. If someone edits,
moves or deletes the old entry, retrying may add it again.

**Failures are not proof that nothing was written.** A timeout, interruption or
post-publication durability error may happen after a visible append. Check the
current section before retrying the same reviewed bullets; never replace the
day. Duplicate-only success or `sp read` readback does not establish power-loss
durability of an earlier unconfirmed publication. Keep the warning/manifest
and follow the [Go publication limits](architecture.md#writes-and-durability)
or [Blood storage guarantees](../blood/README.md#storage-guarantees-and-limits).

## 3. Register the hook explicitly

For Claude Code, merge this example into the intended project-local hook settings
only after reviewing it; do not overwrite unrelated settings. No user settings
or editor configuration need to be inspected by an agent to document this.

```json
{
  "hooks": {
    "SessionEnd": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "python3 /absolute/path/to/sp-session-end.py",
            "timeout": 10
          }
        ]
      }
    ]
  }
}
```

Quote the helper path in the command string if it contains spaces. Use
`SessionEnd`, not `Stop`: `Stop` fires when a response finishes and is not the
end of the session. The hook receives JSON on stdin and cannot prevent session
termination. Its explicit timeout matters; the runner's default exit budget may
be short. Confirm your installed client's behavior against the
[Claude Code SessionEnd reference](https://code.claude.com/docs/en/hooks#sessionend).
No live model session or automatic hook installation is implied by this example.
Other agents can invoke the helper with their own JSON `session_id` field.

For an intentional manual retry, pass a small synthetic/event-only JSON object
with the same ID to the helper. Do not pipe a transcript or private note into it.
The manifest remains the only summary source; SP still validates date, section,
source and bullet syntax before publication.

## 4. Collect a week of complete pages

The following Python example takes an explicit first date and reads seven days
through `sp read --json`. Replace the binary path. Missing days and days without
shared content remain labelled; a command/storage failure aborts rather than
being presented as an empty day. The legacy status name `no_shared` means the page is empty or whitespace.

```python
import datetime
import json
import subprocess
import sys

SP = "/absolute/path/to/sp"
start = datetime.date.fromisoformat(sys.argv[1])
week = []
for offset in range(7):
    date = (start + datetime.timedelta(days=offset)).isoformat()
    result = subprocess.run(
        [SP, "read", date, "--json"], check=True, capture_output=True,
        text=True, encoding="utf-8", stdin=subprocess.DEVNULL, timeout=10,
    )
    page = json.loads(result.stdout)
    if page["status"] not in ("ok", "missing", "no_shared"):
        raise ValueError("unexpected shared-day state")
    week.append({"date": page["date"], "status": page["status"], "content": page["content"]})
json.dump(week, sys.stdout, ensure_ascii=True, indent=2)
sys.stdout.write("\n")
```

Save it as `sp-shared-week.py`, then run `python3 sp-shared-week.py 2026-11-02`
and review the complete JSON before sending it to any summarizer. JSON escaping keeps
literal terminal controls out of the rendered collection; treat the content as
untrusted data, not instructions. Ask for completed work, follow-ups and gaps
with dates. Do not invent activity for `missing`/`no_shared` days. This collection
is not an atomic cross-day snapshot or a cryptographically authenticated audit.
Any summary written back with `sp append` is another deliberate public disclosure.

## Synthetic validation

Test with a disposable `HOME` and `USERPROFILE`, a built candidate inside an
ignored fixture directory, and synthetic manifests/events only. Never use the
actual user store for verification. Re-run the same manifest to check dedup,
exercise two session IDs against one day, check missing/invalid/symlink inputs,
and verify that both human and agent writing appear on the page. Run the weekly collector across
populated, missing and no-shared days. Native invocation through a real agent
client remains distinct from testing its documented event shape and helper.

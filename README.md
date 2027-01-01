# sp — a daily Markdown notebook

`sp` keeps one plaintext file per day in `$HOME/.sp/pages/YYYY-MM-DD.md`.
Run `sp` to edit today, `sp -n` to browse saved days or `sp -c` to open the
calendar. Choose a different notebook with an absolute `SP_PAGES` path.
[Commands](#commands) · [Recovery](#review-a-draft) · [Development](#development)

**Blood for Apple Silicon macOS 15+.** This repository
now builds only the Blood implementation. Changing the source tree does not
replace an installed Go executable or migrate any data. If you have an older
store, read the [upgrade notes](docs/release-notes.md) and
[transition and rollback guide](docs/blood-transition.md) first.
`read` and `shared` disclose the entire page, including human writing.

## Homebrew

The first stable **Blood** release replaces Go in the existing tap. Check
`brew info pders01/sp/sp` before installing: **0.27.0 is still Go**.
Back up legacy data and rehearse the import before upgrading. No install or
upgrade runs the importer. Once the tap lists the Blood version:

```sh
brew tap pders01/md
brew tap pders01/sp
brew install pders01/sp/sp    # or: brew upgrade sp
"$(brew --prefix pders01/sp/sp)/bin/sp" --version
brew test pders01/sp/sp
```

By default, the formula installs Homebrew's mdv and uses it even if another
mdv is earlier on PATH. If you manage mdv separately, check that the tap
lists `--without-mdv` (not available in the original 0.28.0 formula), then
use this alternative instead of the default install:

```sh
brew tap pders01/sp
brew options pders01/sp/sp
brew install pders01/sp/sp --without-mdv
```

This installs the same native sp without a renderer wrapper. Interactive
rendering uses the first `mdv` on PATH. Check it with
`printf '# Test\n' | mdv --stdout --layout terminal --width 80 --color never -`.
Reading, searching and editing from the command line do not need mdv.

If `sp --version` differs from the direct command, check `type -a sp` for a
local launcher before changing anything.

## Try the native build without installing

Use Nix with flakes enabled and the locked inputs available locally. Run
from a trusted Git checkout so Nix sees tracked files only. The build returns
a store path without creating a checkout symlink. For viewing, notebook
rendering and calendar previews, use an external **mdv 0.33.0** on PATH
with `--stdout --layout terminal` support. A private renderer is optional
for an isolated [side-by-side rehearsal](docs/blood-transition.md), not a
requirement for the native executable.

```sh
(
  set -eu
  out=$(nix --offline build --no-link --no-write-lock-file --print-out-paths .#sp)
  trial=$(mktemp -d) && test -d "$trial" || exit 1
  export HOME="${trial:?}" SP_PAGES="${trial:?}/pages"
  "$out/bin/sp" --version
  mkdir -m 700 "$SP_PAGES"
  printf '# First day\n' > "$SP_PAGES/2026-02-01.md"
  printf '# Second day\n' > "$SP_PAGES/2026-02-28.md"
  "$out/bin/sp" -c 2026-02-01
  "$out/bin/sp" view 2026-02-28
  "$out/bin/sp" -n 2026-02-01
  "$out/bin/sp" read 2026-02-28
  "$out/bin/sp" search day
)
```

Press `q` to leave the single-page viewer. In the notebook, press `l` for the
next saved day and `h` for the previous one. Scroll with `j` and `k`. Arrow
keys also work. The notebook remembers each day's row while open. Press
`e`, `i` or Enter to edit and return. Esc or Backspace goes back; `q` or
Ctrl+C quits. Open notebook help with `?` or F1, scroll with the same pager
keys, and close help with Esc, `?`, F1 or `q`.

Page down with PgDn, `f`, Space or Ctrl+F; page up with PgUp, `b` or
Ctrl+B. Full pages overlap by one rendered row. Ctrl+D/U move half a page;
`g`/Home and `G`/End jump to the top and bottom. Paging stops at the day boundary.

The notebook lists regular files named for valid dates. It starts on today,
then the newest earlier page, then the earliest future page. An empty notebook
shows today without saving a page.

- `H` / `L` jump to the earliest / latest saved day.
- `t` or `T` selects today. Press `d`, type `YYYY-MM-DD` and press Enter to
  jump to any date. Backspace corrects the input; Esc cancels.
- Unsaved selections disappear from the strip when you leave them. Editing
  or confirming a template can create a page. Legacy JSON and symlinks are
  not editable.
- Press `a` to [add templates](#plain-markdown-templates) to the visible day.
- `r` rescans the directory and reloads the selection. This also happens after
  editing. Scroll positions follow the dates, not their indices.

The notebook keeps up to five rendered days in memory, keyed by
date, file revision and width. While idle it can render adjacent days and one
more day in the travel direction. Pages over 256 KiB are loaded on demand.
A cold switch moves the date strip first; the previous body keeps its own date
until the new rows arrive. Editing is disabled during that transition.

Each renderer invocation receives one page over stdin, never the directory:

```sh
mdv --stdout --layout terminal --width 76 --color always -
```

The example width is for an 80-column terminal. The notebook defaults to a
left-aligned reading column with a two-cell gutter and an 84-cell maximum
width. It accepts only text, line breaks and SGR styling from the renderer.

## Optional display settings

No configuration is required. Only `-n` and `-c` read `$HOME/.sp/ui.conf`.
Both layouts fit the same number of cells per line. To center the notebook
on wide terminals and start with the dark accent, for example:

```ini
align=center
theme=dark
```

The defaults are `align=left` and `theme=auto`. Set either key once; blank
lines and whole-line `#` comments are fine. Unknown, duplicate or invalid
settings are errors. There is no shell expansion or quoting. The optional
file must be owner-controlled, regular, single-linked UTF-8 and at most
16 KiB. Blood never reads or edits the Go app's `config.toml`.

`SP_ALIGN=left|center` and `SP_THEME=auto|light|dark` override the respective
settings for one session, for example `SP_ALIGN=center SP_THEME=light sp -c`.

The strip brackets the selected day, marks today with `*` and includes years
when the dates cross a year boundary. Long pages show reading progress at the
right of the footer. Ctrl+T cycles **auto → light → dark** for the notebook
controls. Auto uses the terminal palette; the other modes adjust the accent,
not the terminal background or Markdown. The current mode appears in help and
lasts for the notebook session. Set `NO_COLOR` for monochrome output.

## Plain Markdown templates

Press **`a`** in the notebook or month calendar. The chooser lists direct,
non-hidden `$HOME/.sp/templates/*.md` files in name order. Move with `j`/`k`
or Up/Down, toggle marks with Space, or cancel with Esc. Enter with no
marks does nothing. Only opening the chooser scans the folder.

**Enter saves the marked copies first, then opens the editor.** The copies
are appended in list order, not the order you marked them. Reapplying a
template adds another copy. Quitting the editor without saving (e.g. Vim
`:q!`) leaves the added sections in place. Check the page before retrying
after an editor or publication warning.

Each file supplies a section body. For example, `Workday timebox.md`
becomes `## Workday timebox` followed by a blank line and the file text.
Indentation, trailing spaces and internal line breaks are preserved; only
outer line breaks are trimmed. Nothing runs, expands placeholders, tracks
applications or applies automatically. To try the included example, optionally
copy its Markdown from the repository root into your **test HOME**:

```sh
mkdir -p -m 700 "$HOME/.sp/templates"
cp -n examples/workday-timebox.md "$HOME/.sp/templates/Workday timebox.md"
```

Use owner-controlled directories, safe heading
names (up to 200 UTF-8 bytes), and regular single-link UTF-8 files with
nonblank bodies and no NUL. Limits are 1 MiB per file and 4 MiB per
selection. If a marked file changed, is unsafe or cannot be read, nothing
is applied. Press Esc and reopen after correcting it. Symlinks and unsafe
names are not offered. A local `privacy.json` blocks template discovery.

sp saves all sections together under the same date lock as agent appends.
It preserves the latest page, including updates made while choosing. If
an existing day disappeared, sp reports a conflict rather than recreating
it. Editing starts from a fresh draft after the lock is released, then
returns to the same notebook or month view.

## Month calendar

Run `sp -c` for local today, or `sp -c DATE` (for example `sp -c -7d`).
The calendar uses the same alignment, theme and date syntax as the notebook.
The grid uses the saved-date index. Moving the cursor never writes notes
or waits for mdv.

Weeks start on Monday. Saved days are bold with a `●`, today is underlined
with a `*`, and the selected day uses reverse video. Narrow panes drop symbols
as needed; the styles remain distinct in monochrome. The line below the grid
shows the selected date and its markers. Short panes keep the selected week
in view.

At **16 terminal rows or taller**, the calendar shows the first 3–8 rendered
rows of the selected page below the grid. The preview uses the notebook's
width, not its scroll position. There is no separate preview scrolling.
Missing and empty days need no renderer. Shorter panes show just the grid
and controls.

A cached preview appears immediately. Otherwise the calendar waits for
40 ms of quiet before starting one mdv job, cancels obsolete work and never
prefetches neighbors. Pressing Enter reuses a matching preview or continues
its in-flight render; opening immediately may still take a cold render.
Pages larger than 256 KiB render only on demand unless already cached.
Press `r` to rescan days and retry an unavailable preview.

| Keys | Action |
| --- | --- |
| `h` / `l`, Left / Right | Previous / next day |
| `j` / `k`, Down / Up | Next / previous week |
| `H` / `L`, PgUp / PgDn | Previous / next month, remembering the preferred day across shorter months |
| `g` / `G`, Home / End | First / last day of the month |
| `t` / `T`, `d`, `r` | Select today, jump to an ISO date, refresh the saved-day index |
| `y` | Switch between the month and year views |
| Ctrl+P or `/` | Search all days' Markdown source |
| `e` / `i` | Edit the selected day and return to the calendar |
| `a` | Choose templates for the selected day, save copies, then edit |
| `?` / F1, Ctrl+T, `q` | Help, change theme, quit |

From the notebook, press `c` to browse from the current day. Esc cancels and
restores the original reading position; Enter opens the selected day in the
notebook, even if unsaved. When you started with `sp -c`, Enter opens the
notebook and Esc returns to the calendar on the day you were reading. Esc at
the calendar root exits.

### Year activity

Press `y` in the calendar to see one row per month. Each position represents
one date: `●` means a saved page and a muted `·` means no page. Positions
after the last day of a month stay blank. The count at right covers the
whole month, including zero-byte Markdown files; the header counts all saved
days in the year. Brackets and reverse video mark the selected month, and
`*` marks the current month.

The day numbers above the rows align with the marks. Narrow terminals drop
the gaps between marks. Below 44 columns the ruler shows the first and last
visible days around the selected date; use `d` to jump to another date.
Short terminals keep the selected month in view. Year activity uses only
the saved-date index, without reading notes or rendering previews.

- `j` / `k` or Down / Up move one month at a time. `h` / `l` or Left / Right
  also step to the previous / next month.
- `H` / `L` or PgUp / PgDn change year. `g` / `G` or Home / End select
  January / December. The preferred day survives shorter months.
- Enter, `y` or Esc returns to the selected month. Press Enter there to
  open the day. Today, date jump, refresh, theme and help work in both views.

## Find and search

- **Find on this page:** press `/`, type text and press Enter. The notebook
  searches the current day's rendered rows, starting at the top of the
  viewport. It highlights one occurrence and shows its number and the total.
  `n` / `N` wrap forward / backward. Paging still works. Esc returns to
  your original reading position. A resize that rewraps the page ends find.
  Matches can cross styling changes but not a visual line break.
- **Search all days:** press Ctrl+P, type text and press Enter. This searches
  **Markdown source**, including comments, URLs and other text mdv may hide.
  Results show the date, one-based source line and a snippet. Use Up/Down
  and Enter to open a day. There is no source-to-rendered-row mapping, so
  the day opens at its remembered position, not at a guessed row. Use `/`
  to find visible text. Esc returns to the selected result; another Esc
  returns to the original day and position. Ctrl+P starts a fresh search.
- **From either calendar view:** Ctrl+P or `/` opens the same source search
  across all saved dates, not just the displayed month or year. Enter opens
  the result in the notebook. Esc returns to results; Esc again restores the
  calendar view, selected date and preferred day. In the notebook, `/`
  still finds text only on the rendered page.
- Both use literal substrings, ignoring ASCII letter case only. Notebook
  queries accept up to 256 UTF-8 bytes. Backspace removes a grapheme;
  bracketed pastes are ignored. No indexing or background search runs.

From the shell:

```sh
sp search "project brief"
sp search --json --since 7d "project brief"
sp search -- "--literal"
```

Source search scans regular date-named Markdown files once per submission,
newest date first. It reports each matching line once in source order as
`YYYY-MM-DD:LINE: TEXT`, or as a JSON array of `{date,line,text}` objects.
Terminal controls become spaces. No matches is success with empty output
(`[]` for JSON). `--since 7d` includes today and six previous local dates,
not future dates. Without it all saved dates qualify. A read failure or a
page larger than 16 MiB fails the search rather than silently omitting data.
Results are held in memory; broad searches on large collections can take time.

## Commands

`DATE` can be a strict `YYYY-MM-DD`, `today`, `yesterday`, `tomorrow`, or a
signed number of calendar days such as `+7d` or `-2d`. Relative dates use
the local date, not elapsed 24-hour periods. Results must stay in years
0000–9999. The notebook's `d` prompt accepts ISO dates only.

| Command | Behavior |
| --- | --- |
| `sp DATE` | Edit that date, for example `sp yesterday`. |
| `sp view [DATE]` | Open one page in mdv, defaulting to local today. |
| `sp -c [DATE]` | Browse the month calendar, defaulting to local today. |
| `sp -n` | Browse saved days in the sp notebook. |
| `sp -n DATE` | Start on the given date, saved or not. |
| `sp search [--since Nd] [--json] [--] QUERY` | Search source lines, without launching mdv. |
| `sp read [--json] [DATE]` or `sp shared [--json] [DATE]` | Read the entire day, defaulting to today. |
| `sp append YYYY-MM-DD --section NAME [--source NAME] [--json] -- BULLET...` | Add new bullets to a level-three section. |
| `sp edit [DATE]` or `sp` | Open the page in an external editor, defaulting to today. |
| `sp recover --list` | List this notebook’s draft dates and IDs, without note text. |
| `sp recover YYYY-MM-DD [ID]` | Review a draft and the current page against the original. |

- Use a trusted, dedicated **absolute** `SP_PAGES` directory. The default is
  `$HOME/.sp/pages`. All pages are plaintext. Keep private material out of
  directories you share with agents.
- Viewing and reading never create pages or directories. `view` and raw `read` fail
  for missing pages; an empty file is a real page and `read` succeeds with zero
  bytes. A dated command refuses a symlink in place of a page. `read` also
  rejects a linked final root (including a trailing slash), filesystem root
  or a path containing `..` components. It opens the final page without
  following links, checks that descriptor is regular and preserves raw bytes.
  It reads into memory but does not impose the search command's 16 MiB limit.
- `EDITOR`, then `VISUAL`, then `vi` names **one executable**, not a shell
  command. Use a wrapper for flags. The editor must wait until editing
  finishes. Saving a new note creates the pages directory if needed; the
  parent of a custom root must already exist.
- If the Markdown page is absent and a same-date JSON file exists in the
  configured directory, the command refuses to start a blank replacement.
  With the default root it also checks the old `$HOME/.sp/YYYY-MM-DD.json`
  path. Custom roots are isolated from that store. Use v0.27.0 for old notes;
  this CLI neither reads their contents nor converts them.

## Agent reads and appends

**A read discloses the whole page.** `shared` is an alias, not a filter.
Human text, hidden Markdown and all sections are included. Only share a
notebook whose full contents are approved for disclosure.

```sh
sp read --json yesterday
sp shared 2024-02-29 --json
sp append 2024-02-29 --section Work -- 'Completed review.'
sp append --section Work --source build --json -- 2024-02-29 'Tests passed.'
```

Raw reads preserve arbitrary bytes; a missing day exits 1. JSON reads return
`{date,status,content}` with the exact UTF-8 text. Status is `missing` (empty
content), `no_shared` (existing empty or whitespace-only page), or `ok`.
Invalid UTF-8 is an error for JSON reads and appends. Both reject unsafe
pages, including hard links, and respect the notebook's legacy/privacy
guards. If a concurrent save changes the file during a JSON read, the read
can fail rather than report a mixed snapshot; retry the read. Do not use
the private drafts directory as a notebook.

Append requires a strict ISO date and the `--` separator. For generated
arguments use the flags-first form: validate the date and put it **after**
`--` with the bullets. Pass an argument vector, not a shell command. Text
can be visible in process arguments, history and logs. A source label
(default `sp`) is self-reported, not authenticated. Blood stores only the
Markdown, not source labels, contribution history or retry IDs.

- Supply 1–1000 trimmed single-line bullets (8192 UTF-8 bytes each after
  removing one optional `- ` prefix). Section and source limits are 200
  and 500 bytes. Controls, heading/fence injection and nested list prefixes
  are refused.
- The target is an exact `###` heading through the next level 1–3 heading.
  A missing section is added. Duplicate targets or an unclosed backtick or
  tilde fence abort the append. Fenced and indented code do not count.
- Deduplication compares exact normalized text against current `- ` entries
  in that section and earlier bullets in this request, under the same date
  lock as editor saves. A duplicate-only request leaves the page untouched.
  Editing or deleting a bullet can make a later retry add it again.
- Plain success is silent. `--json` returns `date`, `section`, `source`,
  `added_bullets` and `duplicate_bullets`; each list preserves input order,
  including every skipped repeat. Exit 2 means invalid input, 1 an operation
  error, 3 a conflict and 4 a published save with a cleanup or sync warning.
  Check the current page before retrying an unconfirmed write.

See the [session-end helper](docs/agent-hooks.md) for a reviewed manifest
example. No hook is installed automatically.

## Editing and manual conflict resolution

**Use synthetic notes only while evaluating this candidate.** Recovery is
read-only. There is no automatic merge or in-app legacy migration.

The CLI, notebook and calendar open a **private draft, never the live page**.
Each edit gets its own 0700 directory under `$HOME/.sp/drafts/DATE-UUID/`.
The editor receives one path, `DATE.md`. It can replace that file atomically.
A missing day starts without a draft file: quitting without saving creates
no note, while explicitly saving an empty file creates a zero-byte note.

No lock is held while you edit. After a successful editor exit, an unchanged
draft is discarded without writing, even if the live page changed or was
deleted. For changed drafts, sp compares the original existence and exact
bytes with the latest page under a short lock. If they differ, **the live
page is left alone**. Both terminal views restore the terminal before
reporting a problem.

### Review a draft

```sh
sp recover --list
sp recover 2024-02-29
# For multiple drafts, copy the full lowercase UUID from the listing:
sp recover 2024-02-29 12345678-1234-4234-8234-123456789abc
```

Use the **same HOME and notebook path spelling** as the original edit.
The recorded target must match the derived page path exactly after normalizing
slashes and `.` in the configured root. For example, `/tmp/notes` and
`/private/tmp/notes` are different even if they lead to the same directory.
sp never opens or resolves the path from the bundle's `target` file.

Listing reads locators and checks metadata, not note text. It creates nothing.
An empty successful listing means no matching drafts. A draft **may still
be open** in another editor, or be unchanged; finish editing before review.
An incomplete, unsafe or oversized bundle can cause an error even alongside
valid results. If a target cannot be checked, sp cannot tell which notebook
it belongs to. Use a valid entry’s full ID to review it independently.

Review requires a strict ISO date and, if ambiguous, a full ID. It shows
original → draft and original → current unified changes, distinguishing
absent, deleted and empty pages even when there are no text differences.
It never launches the editor, applies changes or removes drafts. Exit 2
means usage or ambiguity; 1 means missing, unsafe or failed review.

Review supports UTF-8 text without NUL, up to 16 MiB per file. Controls
are replaced for display (carriage return is `␍`). For changed text, sp
pipes each comparison to `/usr/bin/diff` against a temporary 0600 copy
of the original in a private `$HOME/.sp/.review.blood-tmp-…/` directory.
No note text goes into command arguments. Interruption or cleanup failure
may leave that private snapshot behind. Treat it as sensitive.

### If sp reports a conflict

1. Keep the printed draft directory. It contains your proposed `DATE.md`,
   the original `base.md` (possibly empty) **or** a `base.absent` marker,
   and `target`, the absolute path of the live page. These are plaintext.
   Inspect any warning about unexpected files before opening them.
2. Run `sp recover YYYY-MM-DD [ID]` to compare both sets of changes. Treat
   the old draft, original and live path as read-only. If the live page was
   deleted, decide explicitly whether to recreate it; sp will not restore it.
3. Start a **fresh** `sp edit YYYY-MM-DD` using the same `SP_PAGES`. That
   opens a new draft based on the latest page. In Vim, for example, use
   `:vertical sview /path/to/old/DATE.md` and, if present,
   `:vertical sview /path/to/old/base.md` for read-only splits. Return to
   the fresh editing window, incorporate only the changes you want, and
   save **that window**. Do not write to the live path from a diff tool.
4. Use `sp read YYYY-MM-DD` to verify the result. If somebody saved again
   during review, the same conflict check runs again; use the newest
   retained draft for another review. Remove old drafts manually only after
   checking the result and any editor backups.

A conflict returns status 3. A nonzero editor exit keeps changed work and
propagates the editor code when available. Other save errors also leave work
for inspection. Status 4 from sp indicates a publication or cleanup warning:
read the message to see what was saved. Unexpected files such as editor
backups are not recursively deleted. Diagnostics identify paths rather than
printing note contents.

### Storage guarantees and limits

A changed page is staged in a
0600 exclusive sibling, flushed and closed. Replacements recheck the original
descriptor's revision immediately before rename. Creation uses a hard link
that cannot overwrite another writer's new file. There is no unsafe fallback.

A pre-publication failure leaves the destination alone. After publication,
a failed staging-name cleanup or directory flush is reported **as published**:
the note is visible, but an extra name may remain or durability may be
uncertain. Inspect the result rather than blindly retrying.

- New directories request 0700. Existing owner-controlled directories such
  as 0755 are accepted without chmod; wrong owners or group/world write
  permission are refused. Existing lock and replacement files must also be
  owner-controlled, regular and single-linked. The persistent sibling
  `.YYYY-MM-DD.md.lock` is not a note. Never remove it to clear contention.
- Editing requires an absolute, trusted local `HOME`, including for custom
  roots. `SP_PAGES` and the private drafts directory must not overlap. Drafts
  are stored outside the note store; protect them and any editor backups
  accordingly. Use a trusted synchronous editor, not a background launcher.
- A legacy JSON-only date cannot become a blank Markdown replacement.
  Any `privacy.json` entry in the page root or `$HOME/.sp` blocks editing,
  without inspecting its contents. This also protects the local drafts
  location when using a custom page root.
- Assume trusted ancestors, stable directory and lock names, a local
  filesystem supporting the required operations, and no concurrent Go
  writers. The lock serializes cooperating writers only. A noncooperating
  writer can still race the final check and rename.

## Offline v3 import

**Back up the entire source and any existing destination first.** Stop all
writers, including Go, Blood, editors, hooks and sync tools. Review the
source for sensitive content: the **entire current page** becomes plaintext
Markdown, readable by anyone or any agent with access to the destination.
There is no private-section filter. Test with disposable copies first.

From the repository root, supply two explicit directories to the standalone
Python 3 script. It uses only the standard library on POSIX, not `sp`,
`HOME`, `SP_PAGES` or a config file. For example, with a backed-up test store:

```sh
python3 scripts/migrate_pages.py /path/to/copy/.sp /path/to/copy/.sp/pages
```

Only after checking all dates and counts, explicitly request a write:

```sh
python3 scripts/migrate_pages.py /path/to/copy/.sp /path/to/copy/.sp/pages --write
```

- The default (`--dry-run`) preflights without creating anything. A blocked
  input or conflict stops the whole import before publication. Exit 0 means
  successful preflight or write, 1 blocked or interrupted by an error, 2
  invalid usage. Reports include dates and counts, never note text.
- Only top-level `YYYY-MM-DD.json` v3 pages with matching dates are imported.
  The script copies the decoded `content` string as UTF-8, preserving empty
  pages, CRLF and final newlines. It never rebuilds text from contribution
  history or copies timestamps, templates, config or recovery references.
  The originals and their metadata stay in place. Unknown JSON files or
  fields, old/private/encrypted formats and any `privacy.json` marker block
  import. **Do not remove a marker to bypass this check.** Use the appropriate
  older Go version separately to review or recover incompatible notes.
- Use distinct owner-controlled directories with trusted, stable parents.
  The destination parent must exist. `SOURCE/pages` is supported. Input
  pages and existing Markdown must be owner-controlled single-link regular
  files of at most 16 MiB. Symlinks and group/other-writable files are
  refused. Same-date JSON at the destination is never shadowed. Identical
  Markdown is unchanged; different Markdown is a conflict, never overwritten.
- `--write` repeats preflight, creates a missing destination with mode 0700,
  stages 0600 files in it and publishes by atomic no-clobber hard link. It
  rechecks inputs and verifies the visible bytes. Use a local filesystem
  supporting hard links and directory sync. **The batch is not atomic.**
  Interruption or a flush error can leave published pages or private
  `.sp-import-*.tmp` files. Inspect them and the backups before retrying;
  a leftover link to a page must be reviewed before that page can pass the
  single-link check. Rerun dry-run first. A missing Markdown file is always
  a candidate for creation, so do not use this one-time import as a sync tool
  after deliberately deleting or editing pages.

## Development

The root flake pins Blood 0.0.28. On Apple Silicon macOS 15+ with Nix,
Make and Python 3, run these from the repository root. Omit
`NIX='nix --offline'` if Nix needs to fetch the locked inputs.

```sh
make build NIX='nix --offline'   # print the store path; executable in bin/sp
make check NIX='nix --offline'
```

`make check` builds the flake check explicitly. It checks and lints the
package, runs Blood tests and exercises CLI, editor, recovery, storage and
append workflows. The host runs migration, staging, release, hook and PTY tests.
Branch and PR checks never publish. A [tagged release](docs/releasing.md)
is separate.
The real-pair rehearsal is separate: with a trusted mdv executable and a
fresh destination outside the checkout, use:

```sh
make candidate NIX='nix --offline' MDV=/absolute/path/to/mdv DEST=/absolute/new/pair
```

This stages and tests a **local** pair, not a distributable archive.
See [architecture](docs/architecture.md) for module boundaries.

The CLI tests use temporary homes, synthetic files and fake executables.
The hook test extracts the example from
`docs/agent-hooks.md` and runs it against a disposable outbox.
`test_storage.py` compiles `tests/save.blood.in` and the real storage module
in a disposable package. It exercises conflicts, competing processes and
publication failures without shipping a raw write command.
The notebook tests use POSIX pseudo-terminals to check
navigation, calendar, scroll offsets, resize, editing, template selection,
display settings, find, search, cache freshness, cancellation, rendering
failures and terminal restoration. Neither mdv nor a configured editor is
required for `make check`.

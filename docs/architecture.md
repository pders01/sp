# One page per date

The CLI, notebook, calendar, templates and optional stdio adapter use
`internal/scratchpad.Manager`. The only editable document is
`Scratchpad.Content`. Format 3 stores that Markdown in `content`, alongside
the date, timestamps, applied template IDs and append history. Contribution
records are historical metadata, not a second source of rendered text.
Reopening a page never restores a bullet the user deleted.

## Reads

`GetByDate` returns the page or an unsaved empty value. `ReadShared` is the
adapter's smaller result type for **the same content**. A missing date, a
saved empty page and a read error are distinct. Legacy versions are handled
only at the storage boundary; see [migration](release-notes.md).

`internal/app` loads saved dates into a single `internal/notebook.Index`
shared by both TUI views. Selecting a date refreshes it from storage.
Rendering and scrolling do not read files. An external edit loads the latest
page rather than using the calendar preview. The editor must wait for the user
to finish editing before it exits.

## Writes and durability

- A one-shot edit saves against its loaded revision. An inline edit compares
  the reviewed Markdown with a fresh load, then saves that revision. A stale
  edit keeps its temporary file for manual review.
- Append validates the request, locks, loads, inserts and publishes. Exact
  duplicate bullets in the target section are ignored. Duplicate-only
  requests do not rewrite the record. Fenced code is not an insertion target.
- Templates append selected sections to the current page. Command templates
  are opt-in and run with the user's permissions, not inside a sandbox.
- Writers take the legacy store lock and then a date lock. SP stages the
  replacement in the same directory, syncs the file and renames it. On Unix
  it then syncs the directory. A failed directory sync is a visible save with
  uncertain crash durability, not rollback. Other platforms do not guarantee
  atomic replacement or directory sync. Locks coordinate cooperating writers
  only; keep backups.

The experimental `cmd/sp-shared-mcp` adapter uses explicit read and append
date grants. It cannot grant consent to migrate an older note.

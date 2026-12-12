# SP architecture

## Where changes belong

- `cmd/sp` selects the operation and wires configuration, storage and editors.
  A recovery review captures a **save policy** and gives the writer a saver
  bound to that policy. The caption is for the reader, not an instruction to
  the saver. An encrypted artifact can be reviewed after privacy is disabled.
- `internal/scratchpad` owns daily records, shared contributions, encryption,
  revision checks, publication and recovery artifacts. The store rechecks the
  reviewed policy under lock, even for a missing date. Keep the checks for
  orphaned ciphertext and incomplete migrations when changing archive reads.
- `internal/notebook` owns the saved-day index. It accepts snapshots, not
  managers, keys or terminal models. Calendar and notebook share this index.
- `internal/editstate` defines how a save changes the comparison baseline
  and what counts as a confirmed recovery. It holds no editor, keys or manager.
- `internal/tui` owns terminal interactions and display state. `App.Update`
  handles literal input before shortcuts, gives both views each resize once,
  and routes privacy-session messages before the chooser and writer. The
  standalone writer also handles its own resize. Writer notices carry a kind
  and diagnostic; neither a storage error nor a recovery path determines the
  kind by its wording.
- `internal/sharedmcp` uses a narrow shared-store interface. It does not need
  the viewer, private editor or key lifecycle to read and append shared text.

## Editor boundaries

The built-in writer lives in `internal/tui`. The embedded Vim implementation
in `internal/embeddedvim` depends on `internal/editorcore`, not on the store or
viewer. `internal/privateedit` owns the embedded editing workflow;
`internal/editorterminal` drives it and currently uses `internal/tui` for
terminal transport. The CLI supplies the concrete implementation. Do not make
all editors implement the embedded editor's UI just to share save rules.

`TestEditorPackageBoundaries` checks direct first-party imports in production
files of these editor packages, including platform-specific files. It does
not check transitive dependencies or authorize an editor to receive plaintext.
See the [privacy guide](privacy.md) for user-facing guarantees.

### Save and recovery decisions

`editstate.Baseline` holds the exact reviewed or published text. It may be
private: never log it. `Save` uses the caller's checked publisher and returns
the outcome of **one attempt**, not the history of the session.

| Outcome | Baseline | Caller action |
| --- | --- | --- |
| Unchanged | Unchanged, confirmed | No store call |
| Rejected or conflict | Keep text and any earlier warning | Retain draft; do not overwrite a conflicting revision |
| Saved | Advance to draft, confirmed | Update views; editor may continue or finish |
| Saved, durability unconfirmed | Advance to draft, unconfirmed | Update views **and** retain draft for retry or recovery |

`ErrDurabilityUnconfirmed` means publication happened. An explicit retry
of identical bytes must still write. Reviewing those same bytes does not
confirm durability; reviewing different text does not transfer the warning
to that text. A review is not itself a save.

The caller still owns the draft and the authority to publish it:

- `internal/tui/private_writer.go` owns the in-memory buffer and conflict
  review. `privacy.go` owns viewer sessions; `private_standalone.go` owns the
  standalone terminal and signal lifecycle.
- `internal/privateedit` serializes embedded operations, checks frozen
  snapshots and uses a generation-bound publisher. A change of authenticated
  key generation invalidates a prepared save. Its result records **prior**
  publication even if a later retry or cleanup fails.
- `cmd/sp/external_edit.go` binds external saves to plaintext. A one-shot
  edit checks the exact original record revision. Inline editing compares
  reviewed Markdown, preserving newer shared updates, then checks the loaded
  revision at publication. The TUI retains failed buffers and uses a fresh
  buffer for review retries.

Encrypted recovery is separate from note publication. A public recipient can
still seal a draft after relock. `editstate.Recovery` requires a nonempty
artifact path **and** no error. Report a published path even when directory
sync fails, but keep the live draft. A successful shutdown handoff releases
ownership so deferred cleanup cannot seal the same draft again.

## Viewer state and archive cost

### Ownership and transitions

`cmd/sp/archive.go` builds one `notebook.Index`. For plaintext stores,
`Scratchpad.SharedSnapshot` supplies presence and shared content from the
same revision as the personal text. Protected archives use only `ReadShared`,
even while unlocked. Attaching the views does not inspect the archive again.
Privacy status, migration checks and orphan-ciphertext detection remain
separate from building this snapshot.

- `Index.Day` reports saved presence, personal presence, shared text and
  independent read failures. An empty shared-only record exists without a
  personal note. A missing date has no saved marker. A public read failure
  invalidates shared text but is not evidence that the note was deleted.
- `Index.Preview` prefers nonempty plaintext and otherwise uses shared text.
  The editor never consumes this fallback. `Protect` drops plaintext and
  prevents later plaintext updates. Decrypted Markdown never enters the index.
- `internal/tui/day_state.go` coordinates updates. Selection and shared-reader
  entry inspect public data, even after an earlier absence. Only entering the
  personal reader fetches a newly discovered or previously unreadable body.
  A publication updates saved presence even before durability is confirmed.
- The notebook's date strip includes visited, unsaved dates. It is not the
  source of saved markers. The reader keeps separate personal and shared
  offsets by date. A locked placeholder or a failed read cannot overwrite
  them. Leaving a protected personal page drops its document and rendered
  lines. The session owns template history and clears it on relock.

### Synthetic benchmarks

Run the synthetic baseline from the repository root:

```sh
go test ./cmd/sp -run '^$' -bench '^BenchmarkArchive$' -benchtime=3x -benchmem
```

Each temporary store has consecutive dates with roughly 1 KiB of personal
Markdown and a short shared update per date. Locked fixtures use real note
encryption and a disposable test key. Setup and key derivation are untimed;
the OS file cache is not flushed. The operations are measured separately:

- `PrivacyStatus` inspects the archive. The CLI requests it for private stores;
  the plaintext measurement is for comparison.
- `LoadAll` includes the privacy check, date listing, page reads and sorted
  dates. It does not include subsequent viewer setup. The original viewer
  performed additional archive reads during setup outside this measurement.
- `CalendarStep` moves between two populated dates in the same month, refreshes
  public data and renders a 100 × 32 frame, without terminal I/O.

Original baseline (85e6206), **milliseconds per operation**, Go 1.26.10,
Apple M2 Pro, darwin/arm64:

| Store | Dates | PrivacyStatus | LoadAll | CalendarStep |
| --- | ---: | ---: | ---: | ---: |
| Plaintext | 100 | 13.9 | 11.4 | 2.00 |
| Plaintext | 1,000 | 103.8 | 100.6 | 1.69 |
| Plaintext | 5,000 | 528.3 | 511.2 | 1.62 |
| Locked | 100 | 24.2 | 12.4 | 1.57 |
| Locked | 1,000 | 136.9 | 122.9 | 1.52 |
| Locked | 5,000 | 622.9 | 578.9 | 1.66 |

A repeat with the shared index on the same machine measured 527 ms plaintext
and 624 ms locked for `LoadAll` at 5,000 dates; calendar steps across the six
cases took 1.7–2.1 ms. The archive operations still scale with date count.
These are short comparison runs, not startup totals or performance thresholds.
They cannot quantify the benefit of removing reads **outside** the timed loop.

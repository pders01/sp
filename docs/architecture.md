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

Preserve these distinctions when sharing behavior between editors:

- A conflict is not permission to overwrite the latest revision. Review the
  new baseline before replacing it. A prepared private save must not survive
  a change of authenticated key generation.
- `ErrDurabilityUnconfirmed` means publication happened. Advance the baseline
  to the published text; keep the warning and distinguish later edits from it.
- Recovery can use a public recipient after relocking. A failed recovery must
  not discard a live draft. Keep a published artifact path even when directory
  sync fails.

## Viewer state and archive cost

Today `loadAll` and viewer setup both do archive-wide work. In plaintext mode
`Notebook.contents` holds personal Markdown; in privacy mode it holds shared
text. A future shared day index should represent public presence and shared
updates separately from personal documents. Preserve absent, empty, locked,
shared-only and unreadable days, as well as reading positions. Never populate
calendar previews by decrypting the archive, even in an unlocked session.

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
- `LoadAll` includes its own privacy check, date listing and page reads. It
  does not include subsequent viewer setup or `SetPrivacy` inspections.
- `CalendarStep` moves between two populated dates in the same month, refreshes
  public data and renders a 100 × 32 frame, without terminal I/O.

Sample **milliseconds per operation**, Go 1.26.10, Apple M2 Pro, darwin/arm64:

| Store | Dates | PrivacyStatus | LoadAll | CalendarStep |
| --- | ---: | ---: | ---: | ---: |
| Plaintext | 100 | 13.9 | 11.4 | 2.00 |
| Plaintext | 1,000 | 103.8 | 100.6 | 1.69 |
| Plaintext | 5,000 | 528.3 | 511.2 | 1.62 |
| Locked | 100 | 24.2 | 12.4 | 1.57 |
| Locked | 1,000 | 136.9 | 122.9 | 1.52 |
| Locked | 5,000 | 622.9 | 578.9 | 1.66 |

These are short comparison runs, not startup totals or performance thresholds.
The archive operations grew with date count; the same-month step did not show
that trend. Repeat on the same host before and after changing archive access.

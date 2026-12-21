# SP architecture

## Where changes belong

- `cmd/sp` parses flags, selects an operation, loads configuration and checks
  terminal descriptors. Each root command owns its flags and manager factory.
- `internal/app` assembles viewers and adapts storage to the UI. A recovery
  review captures a **save policy** and gives the writer a saver bound to
  that policy. The caption is for the reader, not an instruction to the saver.
  An encrypted artifact can be reviewed after privacy is disabled.
- `internal/scratchpad` owns daily records, shared contributions, encryption,
  revision checks, publication and recovery artifacts. The store rechecks the
  reviewed policy under lock, even for a missing date. Keep the checks for
  orphaned ciphertext and incomplete migrations when changing archive reads.
- `internal/notebook` owns the saved-day index. It accepts snapshots, not
  managers, keys or terminal models. Calendar and notebook share this index.
- `internal/editstate` defines how a save changes the comparison baseline
  and what counts as a confirmed recovery. It holds no editor, keys or manager.
- `internal/terminal` owns the byte adapter, Bubble Tea transport, literal
  paste and rejection events, and child process handoff. It has no first-party
  dependencies and knows nothing about editors, keys for encryption or notes.
- `internal/tui` owns navigation, input focus and display state. Writer notices
  carry a kind and diagnostic; neither a storage error nor a recovery path
  determines the kind by its wording.
- `internal/sharedmcp` uses a narrow shared-store interface. It does not need
  the viewer, private editor or key lifecycle to read and append shared text.

## Viewer startup, routing and shutdown

`app.NewViewer` loads the archive, wires both views and installs the editor and
template callbacks without starting a terminal. A protected viewer never gets
an external editor provider. Plaintext readers and external edits share a
loader that rejects encrypted revisions. Template definitions are resolved
only on request, independently of saved template history. The applier checks
the startup policy before rendering and the store checks it again at
publication. Only a completion matching the live chooser's attempt and date
can update the index or start an editor.

`app.RunViewer` owns the session, including explicit plaintext recovery review.
The CLI supplies the terminal runner and report destination. An abnormal return
attempts private draft recovery before teardown. Close waits for owned work
and locks the private session; retained paths and cleanup warnings are reported
afterward. `tui.App.RunSession` can run multiple terminal programs in sequence
without closing the viewer. For configured private Vim, `startPrivateEdit`
queues only the selected date after unlock. The viewer drops its document,
ends its Tea program and releases the appearance subscription before Vim runs.
The CLI supplies the same in-process editor and retained-input recovery loop as
standalone editing. On normal return the viewer reloads the committed day, not
the draft, and restarts its terminal on the same model. A failed terminal or
editor shutdown does not start another reader. Recovery paths are collected
for the final report. The built-in writer stays inline.

`internal/tui/routing.go` derives focus from the live models, not a second
stack of modal state. Both rendering and dispatch consult that same decision.

- Apply resize, appearance, status expiry and background completions separately
  from shortcuts. A resize reaches each base view once. A prompt must not
  swallow a pending external edit result.
- Treat paste and decoded batches as data before testing any shortcut. Help,
  review, find and date entry own their keys. Only the visible view can block
  a session shortcut; the shared reader cannot initiate editing.
- An unlock prompt owns one pending action and date. Authentication failure
  preserves that intent, cancellation clears it, and only the matching job
  can resume it. A duplicate completion cannot open a second writer.

`terminal.Run` retains caller ownership of the input file. The model decides
how to handle a graceful signal and whether Escape ended the session before a
following control key can be delivered. `terminal.Replay` exercises the same
filter with synthetic input and no interactive terminal.

## Editor boundaries

The built-in writer lives in `internal/tui`. The embedded Vim implementation
in `internal/embeddedvim` depends on `internal/editorcore`, not on the store or
viewer. `internal/privateedit` owns the embedded editing workflow;
`internal/editorterminal` drives it without importing the viewer. Both use
`internal/terminal` for transport. The CLI supplies the concrete editor.
Do not make all editors implement the embedded editor's UI to share save rules.

The CLI selects `OpenBundledUI` through the explicit in-memory path. Test
adapters use that same admission and ownership flow. The UI accepts input;
the private workflow only settles snapshots, publishes, recovers and closes.
Checkpoints never fall back to a finishing save. Native `Run` and `OpenDriver`
remain gated by `editorsandbox.Require`, which rejects all platforms before
opening a native editor or preparing private data. An in-process Wasm guest
is not an OS sandbox or a substitute after failed native admission.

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
- `externalEdits` is shared by the calendar and notebook. It resolves the
  editor lazily, reloads the personal baseline for each edit and owns failed
  drafts by date. Each view owns its comparison layout. Missing dependencies
  leave browsing available; there is no post-viewer editor handoff. Switching
  to protected mode drops external baselines and comparisons, not recovery
  files or their report paths.
- External saves are bound to plaintext. The one-shot editor in
  `cmd/sp/external_edit.go` checks the exact original record revision.
  Inline editing in `internal/app/editors.go` compares reviewed Markdown,
  preserving newer shared updates, then checks the loaded revision at
  publication. The TUI retains failed buffers and uses a fresh buffer for
  review retries.

Encrypted recovery is separate from note publication. A public recipient can
still seal a draft after relock. `editstate.Recovery` requires a nonempty
artifact path **and** no error. Report a published path even when directory
sync fails, but keep the live draft. A successful shutdown handoff releases
ownership so deferred cleanup cannot seal the same draft again.

## Consolidation review

The six phases moved responsibility rather than shrinking the product.
The table counts tracked Go lines under `cmd/` and `internal/`, including
comments and blank lines, with `*_test.go` counted separately. It excludes
third-party code, JS, Wasm, scripts and generated assets. Use
`git grep -c '^' <revision> -- 'cmd/*.go' 'internal/*.go'` for per-file counts.

| Measure | Before (9df637d) | After (3d338a2) |
| --- | ---: | ---: |
| Production Go lines | 17,935 | 18,037 |
| Test Go lines | 29,302 | 30,718 |
| Production files | 117 | 128 |
| `cmd/sp` production lines | 1,460 | 1,180 |
| `internal/tui` production lines | 7,570 | 6,894 |
| `internal/tui/privacy.go` lines | 1,105 | 577 |

The final cleanup removed a net 389 production lines compared with 3ba52a3.
The more important change is that fewer paths can make the same decision:

- The saved-day index answers presence and preview questions. Opening a
  reader, editing a note and recording a publication are distinct actions.
  Debug a stale preview at the snapshot or refresh boundary, not in rendering.
- Storage decides whether publication is authorized. The common baseline
  decides what an attempt means for the draft. A controller still owns the
  draft until release; sharing a UI or a single retry policy would obscure
  the different editor and recovery guarantees.
- The application wires the viewer without an interactive terminal. The
  embedded editor can run without the viewer, and the transport imports
  neither. The import test guards direct editor dependencies; it does not
  cover lifecycle behavior. Failure and recovery tests exercise that separately.

### Remaining pressure points

1. **Embedded terminal coordination.** `internal/editorterminal/model.go`
   combines string-valued phases, job kinds, input ownership and shutdown.
   A future change to retry or cancellation should first characterize the
   transitions in `next` and `finished`, especially late receipts and frozen
   actions. Prefer typed operations there over another generic editor layer.
2. **Viewer state.** The TUI is still 38% of production Go. The calendar
   mixes navigation, layout and drawing. The privacy controller still owns
   prompt input, authentication jobs and session lifetime. Extract a pure
   layout calculation or prompt transition when changing that behavior;
   splitting files alone would not narrow the contracts.
3. **Archive memory.** Startup now inspects each listed record once for the
   archive, but the index still retains plaintext previews and shared text.
   The measurements below do not justify a new storage format. Profile
   retained memory with larger synthetic pages before choosing a cache.

These are maintenance priorities. Headless regression tests do not replace
interactive platform checks or an independent security review.

## Viewer state and archive cost

### Ownership and transitions

`Manager.ReadArchive` checks policy, detects incomplete migration and projects
each saved day in one pass. It uses the strict privacy date listing, not the
more permissive `ListDates`. Each bounded read supplies both the policy check
and the viewer's projection of that revision. Strict JSON validation runs
once on the bytes; typed decoding still rejects unknown fields. Only a
legacy schema failure in a plaintext store can become an unavailable day.
Ambiguous policy, orphan ciphertext, invalid protected records and an
unfinished privacy reversal fail startup.

The scan checks metadata again before returning. It does not lock writers,
promise an atomic snapshot across dates, or authorize a later save. Explicit
privacy status, migration completion and publication retain their own checks.
A protected scan validates envelopes but never opens them, even if unlocked.
It reports remaining legacy pages without returning personal text or
template history. The viewer warns before taking over the terminal.

`internal/app/archive.go` adapts this snapshot into one `notebook.Index`.
Later public refreshes use `ReadShared`; a plaintext reader needing a full
record uses `Scratchpad.SharedSnapshot` from the revision it just loaded.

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

- `PrivacyStatus` measures a separate status request. Private direct editing
  still requests status; normal viewer startup no longer does.
- `LoadAll` includes the privacy check, date listing, page reads and sorted
  dates. It does not include subsequent viewer setup. The original viewer
  performed additional archive reads during setup outside this measurement.
- `ViewerStartup` includes the viewer's policy and migration checks, assembly,
  first 100 × 32 layout and frame, and cleanup. It excludes process startup,
  flags, configuration, terminal setup and I/O, and OS theme watchers. Dates
  start in 2000, so today's initial calendar month is outside the fixture.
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

### Viewer startup comparison

Same machine and fixtures, three iterations per case. Times below are
**ms/op**, before (c9e414f) and after (7e11cc4) combining the scans. Before
includes the CLI's separate preflight; after includes the equivalent checks
inside `RunViewer`. To reproduce the subset:

```sh
go test ./cmd/sp -run '^$' -bench '^BenchmarkArchive$/././^(ViewerStartup|LoadAll|CalendarStep)$' -benchtime=3x -benchmem
```

| Store | Dates | Calendar before → after | Notebook before → after |
| --- | ---: | ---: | ---: |
| Plaintext | 100 | 19.1 → 7.1 | 19.9 → 6.5 |
| Plaintext | 1,000 | 153.6 → 46.6 | 144.6 → 47.8 |
| Plaintext | 5,000 | 746.7 → 246.4 | 736.8 → 253.4 |
| Locked | 100 | 23.7 → 10.2 | 23.9 → 7.3 |
| Locked | 1,000 | 230.4 → 73.7 | 233.9 → 68.7 |
| Locked | 5,000 | 1,167.6 → 345.6 | 1,217.8 → 366.8 |

At 5,000 dates, calendar startup allocated 293 → 107 MB/op plaintext and
627 → 217 MB/op locked. These are cumulative allocations, **not** peak or
retained memory. Separately, `LoadAll` took 519 → 236 ms plaintext and
641 → 421 ms locked. Independent short runs vary; do not subtract them to
estimate setup cost. Calendar steps took 1.6–1.9 ms after the change.

Startup still scales with archive size. Checking only the visible month
would miss policy hazards elsewhere. The index still holds all shared
updates and, in plaintext mode, personal documents for previews. Measure
retained memory on larger synthetic documents before adding eviction and
reload rules. Rendering remains free of storage reads.

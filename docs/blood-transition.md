# Moving from Go JSON to Markdown

**Unreleased, machine-local Apple Silicon macOS candidate.** Nothing here
installs a program, replaces Go `sp`, upgrades a store or changes a profile.
Use trusted local executables and a disposable copy of synthetic data. Do not
share this bundle as a portable release. Running `sp-blood` alongside Go is
**only for rehearsal**. The intended endpoint is one installed command,
`sp`, backed by Blood, after migration and verification.

## Native build and optional rehearsal pair

Blood is now the sole implementation in this repository. Prefer native
`sp` with a verified external mdv 0.33.0 on PATH. The first command below
builds only that executable; you can stop after checking its version.
The remaining commands stage an optional isolated pair for testing while
the old installation stays authoritative.

From the sp checkout, with the locked Nix inputs, Blood 0.0.28 and build
requirements already available locally, and a separately built mdv executable,
run in a disposable shell. Stop if any command fails:

```sh
set -eu
SP=$(nix --offline --extra-experimental-features 'nix-command flakes' build \
  --no-link --no-write-lock-file --print-out-paths .#sp)
"$SP/bin/sp" --version

# Optional: use a private copy of a known renderer for this rehearsal.
MDV=/absolute/path/to/compiled/mdv
work=$(mktemp -d) && test -d "$work" || exit 1
pair="${work:?}/candidate"
python3 -B scripts/stage_blood.py --sp "$SP/bin/sp" --mdv "$MDV" "$pair"
"$pair/bin/sp-blood" --version
```

Expect `sp (Blood 0.0.28, unreleased candidate)`. The number identifies the
compiler, **not** a release of sp. The stager runs the supplied programs;
its clean probe environment is not a sandbox. Both inputs must be regular,
executable files without group/other write permission. Use a fresh name
under a trusted local directory with hard-link support. Avoid colons and
control characters in the path. On failure inspect any incomplete output;
retry in a new directory, never overlay another pair.

`bin/sp-blood` runs `libexec/sp` with only the private `libexec/renderer`
directory prepended to PATH for that process and its children. The calling
shell, Go `sp` and system `mdv` are unchanged. Keep the whole directory
intact and stable while in use. Invoke the launcher directly, not via a
symlink, and never put `libexec` on PATH. For this rehearsal the private
renderer isolates the test from the caller's PATH. It is not a permanent
packaging requirement.

### Why this is not a release

- The staged Nix sp has Mach-O `minos 15.0`; the tested mdv 0.33.0 has
  `minos 13.0`. This pair therefore requires arm64 macOS 15 or newer. Check
  **each new build**, not just the host or filename:

  ```sh
  for exe in "$pair/libexec/sp" "$pair/libexec/renderer/mdv"; do
    otool -l "$exe" | grep minos
    otool -L "$exe"
  done
  ```

- mdv 0.33.0 supports `--stdout --layout terminal`; released 0.32.11 does
  not. Staging probes real stdin rendering, Markdown, wrapping, color and
  monochrome instead of trusting a version string. The tested Nix Bun
  build of mdv links directly to
  `/nix/store/…-ICU-…/lib/libicucore.A.dylib` (see `otool -L` above).
  Moving the pair does not bundle or retain that dependency; removal or Nix
  garbage collection can break it. A future release needs a supported mdv
  build (try stock Bun 1.4.5 separately), new dependency and deployment-target
  checks, and testing on a clean machine. There is no signing, notarization,
  redistribution or release claim here.
- Blood uses Markdown, not Go JSON. No automatic migration, encryption,
  historical contribution records, Go config/command templates, MCP server
  or automatic hooks. The copied MIT license covers sp, not the supplied
  renderer or its dependencies. The Python scripts are offline tools, not
  dependencies of the launcher. Interactive editing requires a synchronous
  editor; recovery review uses macOS `/usr/bin/diff`.

## Exercise a private copy

Stop all writers, editors, hooks and sync before copying. Back up the entire
old store, including JSON, metadata, config and any existing pages, templates
and drafts, plus any external recovery buffers or custom notebook directories.
Keep these archives private, **outside the checkout and independent of Git**.
A source commit or tag cannot restore notes, uncommitted drafts, recovery
targets or editor backups. Record the original absolute paths, preserve
permissions and verify a restore to a separate location. Never commit user
data or use the only backup as a writable rehearsal directory. Use a separate,
reviewed **copy** of a plaintext Go v3 store below. Do not point the example
at a real HOME. A clean candidate HOME also isolates config and drafts:
`SP_PAGES` alone does not.

```sh
# Set pair to the absolute staged directory if starting a new shell.
trial=$(mktemp -d) && test -d "$trial" || exit 1
copy=/absolute/path/to/disposable-v3-copy
(
  set -eu
  export HOME="${trial:?}" SP_PAGES="${trial:?}/pages"
  python3 -B "${pair:?}/migrate_pages.py" "${copy:?}" "$SP_PAGES" --dry-run
)
```

**Stop and inspect every date and count.** Only after a clean preflight
and explicit approval to populate the disposable copy, in the same shell:

```sh
(
  set -eu
  test -d "${trial:?}"
  export HOME="$trial" SP_PAGES="$trial/pages"
  python3 -B "${pair:?}/migrate_pages.py" "${copy:?}" "$SP_PAGES" --write
  python3 -B "$pair/migrate_pages.py" "$copy" "$SP_PAGES" --dry-run
  candidate="$pair/bin/sp-blood"
  "$candidate" read --json 2024-02-29
  "$candidate" search -- 'example'
  "$candidate" -n 2024-02-29
  "$candidate" -c 2024-02-29
  "$candidate" recover --list
)
```

Use a date and search term from the fixture. Verify complete page bytes,
empty and missing dates, and that rerunning preflight reports only unchanged
pages. Check rendering, resize, edit, cancel and return (`q` exits the views).
Try a disposable append and a concurrent stale edit; confirm the latest page
survives and `recover DATE [ID]` only reviews retained changes. The stager
does not run this import. From the checkout, test staging, the compiled
pair, migration and preservation of both divergent Markdown and drafts:

```sh
python3 -B scripts/test_stage_blood.py --candidate "${pair:?}"
python3 -B scripts/test_migrate_pages.py
```

**Disclosure:** the whole current page becomes plaintext Markdown, including
human writing and hidden content. `read` and `shared` disclose it all. Do not
import unapproved material. The importer accepts only matching current v3
pages, not private/encrypted or older notes. Never remove `privacy.json` to
force a conversion. It copies content, not historical bullets or timestamps.
It never replaces a different Markdown page. Publication is per page; inspect
visible files and any `.sp-import-*.tmp` after interruption. Retry preflight
only after review. Missing Markdown can be recreated, so this is not sync.

## Later cutover — separate approval required

1. **Finish the rehearsal first.** Resolve the renderer and distribution
   blockers above. Record how to restore the exact Go version, executable
   location, settings and hook configuration. Keep a verified offline copy
   or installer for rollback, not a second installed command.
2. **Freeze writers and migrate a fresh copy.** Take and verify new independent
   archives. Account for every date, empty page, legacy or encrypted exception,
   missing or deleted day, divergent Markdown, external buffer and unresolved
   recovery. Verify file ownership, permissions and exact page bytes against
   the original v3 content. Check editor saves, recovery, rendering, search
   and every intended hook or automation against the proposed notebook.
   Keep the same HOME and notebook path spelling for draft discovery. If
   anything is missing or unverified, stop here; Go remains authoritative.
3. **Verify the final renderer.** Once a released mdv on PATH passes the
   terminal layout, width and color probes, the native Blood `bin/sp` can
   use it directly. Test that executable in the intended environment,
   including the PATH seen by automated callers. There is no need to ship
   another mdv. If deliberately deploying a private pair instead, keep its
   `libexec` tree together and name the real launcher `bin/sp`; do not
   symlink the rehearsal launcher.
4. **Switch only after verification.** Change the existing `sp` entry point
   and reviewed callers to the verified Blood build and Markdown store.
   Confirm command resolution, `sp --version`, rendering, readback and editing
   in the final location before resuming writers. Retire the Go installation
   through its original install method and remove rehearsal aliases. Keep
   the data archives, not two installed applications.

## Rollback after a switch

1. Stop writers and hooks. Archive the current Markdown store, the Blood
   `.sp` directory (especially `drafts`), external notebooks and editor
   backups **separately from both Git and the pre-switch backup**. Run
   `recover --list` with the original Blood paths. Inspect each draft against
   its baseline and latest page. Preserve unresolved bundles intact.
2. Restore the recorded Go executable and settings from the offline archive
   or installer. Start from the unchanged Go store or restore its verified
   backup to a separate location. Compare additions, changes **and deletions**
   since import. Reconcile wanted changes manually in fresh Go edits; there
   is no reverse importer. Do not rerun migration over divergent pages or
   discard drafts because an older JSON copy exists.
3. Verify dates and text, command resolution and callers before resuming
   hooks. Keep the Blood pair and recovery data archived until reconciliation
   and backup checks are complete.

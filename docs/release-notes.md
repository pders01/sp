# SP v0.25.0

This release focuses on faster notebook and calendar startup, more reliable
navigation, and safer handling of interrupted edits. It does not change the
daily note format, encryption scheme or default editor.

## Changes since v0.24.0

- **Faster startup.** The viewer checks privacy policy and builds previews in
  one pass. In a headless benchmark with 5,000 synthetic dates, calendar
  setup through the first frame and cleanup took 246 ms instead of 747 ms
  for plaintext stores and 346 ms instead of 1,168 ms for locked stores.
  These measurements exclude process startup and terminal I/O.
- **Calendar and notebook.** Wide Unicode previews no longer wrap into
  duplicate calendar week rows. Selecting a date or opening shared updates
  with `c` checks for new contributions, even when no update was visible
  at startup. Visiting an unsaved date does not create a saved marker.
- **Private writing.** The built-in writer checks the encoded document size,
  including JSON escaping and template history. It rejects an oversized note
  rather than opening a blank draft. Leaving a protected personal page drops
  its decrypted display and keeps its reading position.
- **Saving and recovery.** Graceful viewer shutdown waits for encrypted
  recovery of changed private drafts. A failed recovery keeps the draft
  available for retry. A published save with unconfirmed durability remains
  distinguishable from a rejected save, including during conflict review.
  Plaintext editing refuses to save under a changed privacy policy.
- **Input and templates.** Pasted or malformed input cannot confirm a
  replacement or submit a previously entered date. Only the active template
  request can update a day or open an editor. If the external editor is
  unavailable, the viewer stays open for browsing.

See the [privacy guide](https://github.com/pders01/sp/blob/v0.25.0/docs/privacy.md),
[embedded Vim guide](https://github.com/pders01/sp/blob/v0.25.0/docs/embedded-vim-integration.md)
and [benchmark methodology](https://github.com/pders01/sp/blob/v0.25.0/docs/architecture.md#viewer-startup-comparison).

## Compatibility and privacy limits

- **Windows interactive views, masked prompts and private editing remain
  unavailable** pending a safe console adapter. Cross-compilation and unit CI
  do not establish Windows interactive support. Shared CLI operations and bare
  legacy external editing remain separate existing paths.
- Capability-limited in-memory Wasm execution is **not native OS enforcement**,
  an independent security audit or crash-proof persistence. The host/interpreter,
  memory, paging/dumps, display capture and unrestricted same-user code remain
  relevant risks. No native sandbox backend or plaintext private-editor fallback
  is enabled.
- This is bounded Vim compatibility, not full Vim/Neovim parity: no vimrc,
  plugins, clipboard, shell/filesystem commands, tabs/windows, language formatting
  or full regex/options/mapping parity. Replace-mode Backspace moves left; it
  does not restore overwritten text. Complex virtual-column/block semantics
  remain limited.
- Graceful ownership/recovery handling cannot guarantee the latest unacknowledged
  text after a guest fault, SIGKILL, host crash or power loss. Failed/uncertain
  recovery retains ownership; interruption is not rollback or discard consent.
- Privacy remains opt-in; shared text, provenance, dates and sizes are public.
  Stop old writers and back up the store before migration. Re-enable is not a
  passphrase change, data-key rotation, revocation or secure erasure. Command
  templates remain trusted user programs, not sandboxed integrations.
- The opt-in embedded Vim editor has a 1 MiB note limit. The built-in
  writer remains the default. The separate experimental shared-only MCP
  adapter is not included in release archives.

## Building from source

Source builds still require `third_party/cancelreader`; version-suffixed
`go install ...@version` is unsupported while the local replacement is required.

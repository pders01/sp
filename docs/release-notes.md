# SP v0.26.0

You can now edit encrypted notes in Vim without leaving the notebook or
re-entering your passphrase for each edit. The note format, encryption scheme
and default editor are unchanged.

## Changes since v0.25.0

- **Vim in the notebook and calendar.** If you already use `editor.private = "vim"`,
  that preference now applies to `sp -n`, `sp -c` and editing after inserting
  templates. Press `e` to edit and use `:wq` to return to the same day. Recovery
  review still uses the built-in writer.
- **One unlock per session.** A normal save or confirmed cancellation returns
  to the unlocked viewer. Press `Ctrl+L` in the viewer to relock. Inside Vim,
  `Ctrl+Q` or `Ctrl+Z` requests recovery and closes the session. Separate SP
  processes do not share the unlock.
- **Jump to today.** Press `t` in the notebook, just as in the calendar. It
  uses the current date even after midnight and doesn't create a saved page.
- **Quieter editing.** Vim no longer prints a startup banner. Unlock prompts,
  help and recovery messages are shorter.

See the [privacy guide](https://github.com/pders01/sp/blob/v0.26.0/docs/privacy.md)
and [embedded Vim guide](https://github.com/pders01/sp/blob/v0.26.0/docs/embedded-vim-integration.md).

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

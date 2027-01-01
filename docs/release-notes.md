# Upgrade notes: Blood on Apple Silicon macOS 15+

**Breaking change from Go 0.27.0.** The archive includes the standalone
migration script and upgrade guide. Homebrew puts these under
`$(brew --prefix pders01/sp/sp)/share/sp/`. The command needs mdv 0.33.0
or a compatible later renderer for interactive Markdown. There are no
Intel, Windows or Linux builds in this release.

This is a source replacement, not an in-place upgrade of an installed
application. The new `sp` reads date-named Markdown, **not** Go JSON.
It does not load `config.toml`, run command templates or include an MCP
server. Both `read` and `shared` return the **whole day**. Review all callers.

Before any switch, stop writers and hooks. Archive the entire old store,
custom roots, destination pages, drafts, editor backups and other state
outside Git. Verify a separate restore and keep the previous executable
available offline. Rehearse on disposable copies only.

- **Plaintext v3:** the [offline importer](../README.md#offline-v3-import)
  copies current content only, never contribution history or configuration.
  Start with a dry run. Empty, missing and deliberately deleted pages differ.
- **Older, split or encrypted stores:** stop. Use the compatible previous
  release with its original configuration to review and recover the material
  separately. Do not remove privacy markers or expose personal notes to
  agents to make an import pass.
- **Unfinished work:** reconcile old editor buffers with the appropriate
  old tool. Blood [draft review](../README.md#review-a-draft) is not a
  reader for older recovery formats.

Follow the [verification, cutover and offline rollback guide](blood-transition.md).
Retire installed Go only after migration and verification. There is no
automatic reverse conversion.

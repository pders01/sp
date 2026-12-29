# One shared page per day

**Breaking change.** SP is a plaintext scratchpad. The editor, calendar,
notebook, `sp read`, `sp shared`, and the experimental MCP read tool all see
the same Markdown. Agent updates are editable in place. Any integration that
previously read just agent contributions will now read human writing too.
Disable or review those integrations before upgrading.

The privacy commands, built-in private editor and embedded Vim engine have
been removed. Set `EDITOR` or `VISUAL` instead and remove `[editor].private`
from your config. Use `sp recover --list` for retained external editor buffers.

## Before upgrading

1. Stop older processes and automatic hooks. Back up the entire `~/.sp`
   directory, including hidden files. Keep the previous binary available.
2. If you have an encrypted store, **do not remove or edit privacy.json**.
   Use v0.26.1 with the original store to unlock and recover your material.
   Keep secrets in a different application. The safest option is to preserve
   the complete old store separately and start with a fresh directory, copying
   only reviewed non-sensitive text into new pages. This build cannot open
   encrypted notes or encrypted recovery files.
3. If you intentionally want all old notes in plaintext, the previous
   version's `sp privacy disable` converts them locally. That operation writes
   **all** personal notes to disk in plaintext. It does not grant agents access
   through this build. Finish the conversion in the previous version before
   proceeding. A completed disabled marker can stay in place.
4. For an old plaintext personal page, review the personal note and agent
   updates first. Run `sp migrate YYYY-MM-DD --share` only if you intend to
   make the entire day agent-readable. It writes one format-3 record, personal
   text first, followed by updates. Repeating the command does not duplicate
   updates. Agent-only pages are already shared and upgrade on the next save.
   New dates need no migration.

Old versions cannot read format 3. To roll back, keep any new work separately
and restore the complete backup with its matching binary. Do not alternate
versions against a live directory.

Interactive notebook, calendar and draft review require macOS or Linux.
Windows supports external editing and the noninteractive read/append commands.

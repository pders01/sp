# sp

A daily scratchpad for the terminal. **One date, one Markdown page, shared by
you and your agents.**

Write a thought, paste a command, or let a tool add the result of a build. Open
the page later and edit any of it in your usual editor. No folders to organise,
task lifecycle to manage, or separate agent inbox to check.

**Everything is plaintext. Keep secrets elsewhere.** A tool allowed to read a
day can read everything on that page, including what you typed. SP does not
send notes anywhere on its own.

## Everyday use

```sh
sp              # edit today's page
sp -n           # browse the notebook
sp -c           # browse the calendar
sp read 2026-03-26
sp append 2026-03-26 --section Work --source build -- 'Tests passed'
```

The last command adds a bullet under `### Work`, creating the heading if
needed. It skips exact duplicates in that section, even if a human wrote them.
Both commands support `--json`. The old `sp shared` name is an alias for
`sp read` and now returns the **whole page**. Review existing hooks before
using them. See [agent integration](docs/agent-hooks.md).

SP uses `$EDITOR`, then `$VISUAL`, then an available editor. GUI editors must
wait until editing is finished:

```sh
export EDITOR=vim
# or
export EDITOR="code --wait"
```

### Getting around

The calendar and notebook share these shortcuts. Editing keys depend on the editor.

| Key | Action |
| --- | --- |
| `Enter` | Open the selected day or edit its note |
| `e` / `i` | Edit the selected day |
| `t` | Return to today without saving a page |
| `d` | Jump to a `YYYY-MM-DD` date |
| `a` | Append template sections |
| `Ctrl+T` | Cycle auto, light, and dark themes |
| `F1` | Contextual help |
| `Esc` | Go back or close a dialog |
| `q` | Quit a viewer |

In the notebook, Left/Right or `h`/`l` browse saved dates; Up/Down or `k`/`j`
scroll. In the calendar, arrows or `h`/`j`/`k`/`l` move between dates.

## Upgrading from a split notebook

Back up `~/.sp` first. Do not mix old and new binaries on the same store.

- **Old personal notes are not automatically shared.** Review each old page
  with the previous version and move anything sensitive elsewhere. Then run
  `sp migrate 2026-03-26 --share` for that date. This combines the personal
  Markdown and agent updates in place. Old agent-only pages need no conversion.
- **Encrypted notes stay untouched.** This version has no unlock or decryption
  commands. Use the previous version (v0.26.1) separately to recover them.
  See [upgrade and recovery instructions](docs/release-notes.md).

## Storage and recovery

Pages live in `~/.sp/YYYY-MM-DD.json`. Opening a viewer does not save a page.
If another writer changes the page while you edit, SP refuses to overwrite
their changes and keeps your temporary buffer. In a viewer press `e` to review
it, or use `sp recover --list` and `sp recover --date YYYY-MM-DD <file>`.
Temporary files are not backups. Append history can retain original bullets
even if you later remove them from the page.

## Configuration and templates

Settings live in `~/.sp/config.toml`. See
[`config.example.toml`](config.example.toml) for all options.

```toml
[ui]
icons = "unicode"  # or "nerd"
theme = "auto"     # "auto", "light", or "dark"

[templates]
allow_commands = false

[[templates.items]]
name = "Meeting notes"
file = "~/.sp/templates/meeting.md"
```

Press `a` on a day to append selected templates as Markdown sections. Existing
content is preserved; selecting an already-applied template appends another copy.
Templates save before opening the editor, so cancelling the editor does not undo
the insertion.

Command templates require `allow_commands = true` and run with your account's
permissions. They are not sandboxed. Only enable commands you trust.

## Installation

### Homebrew

```sh
brew tap pders01/sp
brew install sp
```

### From source

Requires Go 1.25.13 or later.

```sh
git clone https://github.com/pders01/sp.git
cd sp
make install
```


Build from a complete checkout because SP includes a local terminal-reader
patch. Released Homebrew builds may predate the one-page format.
Interactive views support macOS and Linux. Windows supports external editing
and the read and append commands, but not the interactive viewers.

## Development

The [experimental Blood CLI](blood/README.md) builds separately and uses mdv
to render Markdown pages. The [local transition rehearsal](docs/blood-transition.md)
uses `sp-blood` alongside Go for testing only. After a separately approved,
verified migration, Blood will replace Go as `sp`. Nothing switches automatically.

```sh
make build
make test
make test-race
make lint
```

See [architecture](docs/architecture.md) and [release steps](RELEASE.md).

## License

MIT. Bundled dependencies retain their respective licenses.

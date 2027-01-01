# One Markdown page per date

`main.blood` dispatches the [CLI](../README.md#commands). The notebook,
calendar and command-line tools share a directory of date-named Markdown
files. Empty and missing are distinct. There is no separate agent document,
history database or background index. The former JSON format is an input to
the [standalone importer](../README.md#offline-v3-import), not a runtime store.

## Browsing

`notebook.blood` handles input, view changes and editor handoff. Calendar
and year views share its selected date and rendered pages. `renderer.blood`
feeds Markdown to mdv on stdin; `cache.blood` keeps up to five days, keyed
by date, revision and layout. `find.blood` matches visible rows, whereas
`search.blood` searches source text, including content hidden by rendering.

## Writes and durability

- `edit.blood` captures the original bytes or absence and opens a private
  draft. No lock is held during editing. A conflicting save retains the
  draft. `recover.blood` supports [read-only review](../README.md#review-a-draft).
- `agent.blood` and `templates.blood` modify the latest page under the same
  day lock. Deduplication applies to agent bullets, not template copies.
- `storage.blood` checks the baseline, syncs a private sibling, then publishes
  by rename or no-clobber link. A cleanup or directory sync failure after
  publication is not a rollback. Inspect the visible page before retrying.

Locks coordinate cooperating writers only. See the [storage limits](../README.md#storage-guarantees-and-limits)
and [rollback procedure](blood-transition.md#rollback-after-a-switch).

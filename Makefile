NIX ?= nix
NIX_BUILD = $(NIX) --extra-experimental-features 'nix-command flakes' build --no-link --no-write-lock-file

.PHONY: build check candidate host

build: host
	@$(NIX_BUILD) --print-out-paths .#sp

check: host
	$(NIX_BUILD) .#checks.aarch64-darwin.sp
	python3 -B scripts/test_release.py
	python3 -B scripts/test_migrate_pages.py
	python3 -B scripts/test_stage_blood.py
	@set -e; out=$$($(NIX_BUILD) --print-out-paths .#sp); \
		python3 -B test_hook.py "$$out/bin/sp"; \
		python3 -B test_notebook.py "$$out/bin/sp"

# Optional private renderer for local rehearsal, never an install or release.
candidate: host
	@set -e; : "$${MDV:?supply MDV}" "$${DEST:?supply a fresh DEST}"; \
		out=$$($(NIX_BUILD) --print-out-paths .#sp); \
		python3 -B scripts/stage_blood.py --sp "$$out/bin/sp" --mdv "$$MDV" "$$DEST"; \
		python3 -B scripts/test_stage_blood.py --candidate "$$DEST"

host:
	@test "$$(uname -sm)" = "Darwin arm64" || { echo "Requires Apple Silicon macOS" >&2; exit 1; }

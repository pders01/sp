# Releasing sp

Only Apple Silicon macOS 15+ is built. No Go, GoReleaser, private renderer
or installer is part of the release. The native executable is ad-hoc signed,
not notarized. The package script uses Python 3.12+ and the locked Nix flake.

1. Review the [upgrade notes](release-notes.md), including plaintext migration,
   and run `make check`. Confirm that Homebrew's `pders01/md/mdv` provides
   terminal layout and that the sp repository's existing `HOMEBREW_TAP_TOKEN`
   has Contents write permission on **pders01/homebrew-sp only**.
2. Rehearse locally from the repository root with a clean index. Use a new
   destination; replace the example version with the intended tag.

   ```sh
   work=$(mktemp -d) || exit 1
   python3 -B scripts/release.py v0.28.0-rc.1 "$work/release" --offline
   (cd "$work/release" && shasum -a 256 -c checksums.txt)
   ```

   The script exports the Git index, stamps only that copy, builds with
   Blood 0.0.28, verifies architecture, system linkage and code signature,
   and checks read/write on a temporary notebook using the extracted sp.
   The direct checkout build still identifies itself as a candidate.
3. After review, push the approved commit, then its version tag. **Release**
   checks the code and released renderer, then publishes
   `sp_Darwin_arm64.tar.gz` and `checksums.txt`. Tags use `vX.Y.Z`; suffixes
   `-alpha.N`, `-beta.N` and `-rc.N` publish prereleases without tap updates.
4. For stable releases **Update Homebrew tap** downloads the published
   archive and checksum, validates both, and commits only `Formula/sp.rb`
   to the existing tap. The first conversion expects the exact generated
   Go 0.27.0 formula. If the tap changed, review before changing the guard
   in `scripts/update_homebrew.py`. Maintain the formula in `scripts/sp.rb.in`.
5. Check the tagged release assets and run the [Homebrew checks](../README.md#homebrew)
   on a clean host. Check both the default renderer and a fresh
   `--without-mdv` install with an independently managed mdv on PATH.
   Do not test a package upgrade on an unarchived notebook.

If the tap job fails after publication, correct its prerequisite, then use
**Actions → Update Homebrew tap → Run workflow** on `main` with the published
stable tag. It does not rebuild or retag. An identical update is a no-op;
a downgrade or changed formula at the same version is rejected. Publish
a new version for corrections. A failed tap update does not roll back a
published release.

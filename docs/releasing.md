# How a release is made

A release of the `whisker` command goes out automatically on a merge to `main`. It is a separate flow from the deploy of the site (whisker.oreha.dev), and this file is not shown on the site.

## The flow

1. A push to `main` runs **Auto Release** (`.github/workflows/auto-release.yml`).
2. semantic-release reads the gitmoji of the commits since the previous tag and decides the next version (`.releaserc.json`).
   - `:boom:` 💥 → major
   - `:sparkles:` ✨ / `:rocket:` 🚀 → minor
   - `:bug:` 🐛, `:memo:` 📝, `:recycle:` ♻️ and most other gitmoji → patch
   - If no commit qualifies, there is no release
3. Once the version is decided, it pushes to `main` a `:bookmark: release: vX.Y.Z` commit that updates `CHANGELOG.md`, and the tag.
4. From that tag, **GoReleaser** (`.github/workflows/goreleaser.yml`):
   - builds `whisker` for linux / darwin (amd64 and arm64) and windows (amd64), and puts
     `whisker_X.Y.Z_<os>_<arch>.tar.gz` (`.zip` for windows) and `whisker_X.Y.Z_checksums.txt` on the GitHub Release
   - writes the Homebrew cask `whisker` to `Casks/whisker.rb` in 135yshr/homebrew-tap. The cask depends on the `go` formula, since `whisker run` / `build` / `test` build with the go command
   - builds with the latest patch of the Go version in `go.mod`. A user's Go can still be newer than that: `whisker` then reads the types of Go packages from their source, which the `newer-go` job of CI tries
   - signs and notarizes the macOS binaries (if that is set up; see "Signing and notarizing for macOS" below)

A push that changes only the site (`content/`, `layouts/`, `static/`, `data/`, `archetypes/`, `hugo.toml`, `CNAME`) does not run the release. Its commits are still counted the next time the release runs (a 📝 push that changes only `docs/` or the README runs it too), and the highest gitmoji among all commits since the previous tag decides the version. Merging a 🐛 after a site-only 💥 gives a major release.

## Before the first release

The version numbers continue from the releases Whisker had before it got its own repository: v0.62.2 is the last of them. Create it as this repository's baseline tag **before** merging the pull request that adds the release pipeline.

```bash
git fetch origin main
git tag v0.62.2 7d8b5b69c42bf88ae5970a3661dea966d901850c
git push origin v0.62.2
```

Without this tag, semantic-release makes the first release v1.0.0, and that number stays in the tag, the GitHub Release, the CHANGELOG and the cask. With the tag, the next ✨ produces v0.63.0.

## Required GitHub Secrets

Register them under **Settings > Secrets and variables > Actions** in the repository.

| Secret | Purpose | Without it |
|--------|---------|------------|
| `TAP_GITHUB_TOKEN` | Writes the cask to 135yshr/homebrew-tap. A fine-grained token that can write to that repository's Contents | The release fails at the cask step |
| `MACOS_SIGN_P12` | The Developer ID Application certificate (the .p12 in Base64) | The release goes out without signing and notarization |
| `MACOS_SIGN_PASSWORD` | The password of the .p12 | Same as above |
| `MACOS_NOTARY_KEY` | The App Store Connect API key (the .p8 in Base64) | Same as above |
| `MACOS_NOTARY_KEY_ID` | Its Key ID | Same as above |
| `MACOS_NOTARY_ISSUER_ID` | Its Issuer ID | Same as above |

`GITHUB_TOKEN` is provided by Actions. semantic-release uses it to push the release commit and the tag to `main`, so it fails if the branch protection on `main` rejects pushes from GitHub Actions.

If semantic-release fails after it has pushed the tag (for example when the push of its own record, `refs/notes/semantic-release-vX.Y.Z`, is rejected), GoReleaser still runs as long as the tag is on GitHub. The workflow shows a warning. Auto Release fails only when the failure happens before the tag gets there.

## Releasing by hand

Running **Release a Tag** (`.github/workflows/release-tag.yml`) in Actions publishes the GitHub Release and the cask for a tag that already exists. Use it to publish again a tag whose automatic release failed partway. Unchecking `notarize` publishes without notarization from the start. The configuration (`.goreleaser.yaml`) is taken from the branch the workflow is run on.

The cask is overwritten with the version of the tag that was run. Publishing again a tag older than the latest makes `brew install whisker` install the old version, so after publishing an old tag again, publish the latest tag once more to restore the cask.

## Signing and notarizing for macOS

So that Gatekeeper does not block a `whisker` installed with Homebrew, the binaries are signed with an Apple Developer ID and notarized.

### The release goes out even when notarization fails

Notarization depends on the state of the Apple Developer account (when an agreement expires, every submission is rejected with `403 FORBIDDEN.REQUIRED_AGREEMENTS_MISSING_OR_EXPIRED`). So `goreleaser.yml` first tries only the signing and notarization, in a release that publishes nothing (`--skip=publish`). GoReleaser signs and notarizes as part of the build, and `--skip=publish` leaves out only the GitHub Release and the cask, so this shows whether notarization works.

- If notarization worked, the real release is made with signing and notarization. If this real release fails (a failed upload to the GitHub Release or the tap, or a temporary notarization failure), the workflow fails. It does not switch to a release without notarization, so that notarized archives are never replaced by unsigned ones. Publish it again with **Release a Tag**
- If notarization did not work, the release is made without notarization, with `SKIP_NOTARIZE=1`

Notarization runs twice, once in the trial release and once in the real one, so it takes that much longer. When a release went out without notarization:

- The GitHub Release, the archives and the cask are published
- The macOS binaries are unsigned. The cask removes the `com.apple.quarantine` attribute at install time, so a `brew install` runs as it is. An archive downloaded directly needs `xattr -d com.apple.quarantine ./whisker`
- The workflow shows the warning `macOS binaries not notarized`

To restore notarization, accept the expired or unsigned agreements at [Apple Developer - Agreements](https://developer.apple.com/account). Releases are notarized again automatically from the next one.

### Creating the certificate and the API key

This section is not needed if a Developer ID certificate and an API key you already have are registered under the names above.

1. **Developer ID Application certificate**
   1. In Keychain Access.app, use "Certificate Assistant > Request a Certificate From a Certificate Authority..." to save a CSR to disk
   2. At [Apple Developer - Certificates](https://developer.apple.com/account/resources/certificates/list), choose **Developer ID Application**, upload the CSR, download the `.cer`, and double-click it to add it to the Keychain
   3. In Keychain Access.app, export "Developer ID Application: Name (TEAM_ID)" as **Personal Information Exchange (.p12)**. The password you set is `MACOS_SIGN_PASSWORD`
   4. The output of `base64 -i /path/to/certificate.p12 | pbcopy` is `MACOS_SIGN_P12`
2. **App Store Connect API key**
   1. Under "Team Keys" at [App Store Connect - Keys](https://appstoreconnect.apple.com/access/integrations/api), create a key with **Developer** access
   2. The Key ID in the list is `MACOS_NOTARY_KEY_ID`, and the Issuer ID at the top of the page is `MACOS_NOTARY_ISSUER_ID`
   3. The `.p8` can be downloaded only once. The output of `base64 -i /path/to/AuthKey_XXXXXXXXXX.p8 | pbcopy` is `MACOS_NOTARY_KEY`

### Checking

```bash
brew update && brew upgrade whisker
whisker version
codesign -dv --verbose=4 "$(which whisker)"
```

If `Developer ID Application: ...` is shown, the binary is signed.

### When it does not work

- notarize is skipped: check the Secret names for typos (`MACOS_SIGN_P12` and so on)
- "certificate is not valid": check that it is a Developer ID **Application** certificate, not Installer, and that it has not been revoked
- "authentication failed": check that the API key's access is Developer or higher, that the Key ID and Issuer ID are correct, and that the Base64 has no line breaks

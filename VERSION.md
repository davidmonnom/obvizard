# Release Obvizard

## 1. Bump the version

Set the same version (e.g. `0.2.0`) in these files.

| File | Fields |
| --- | --- |
| `build/config.yml` | `info.version` |
| `build/darwin/Info.plist` and `build/darwin/Info.dev.plist` | `CFBundleVersion`, `CFBundleShortVersionString` |

The Debian package takes its version from `build/config.yml`.

## 2. Publish on GitHub

Merge the version bump into `main`. From the release commit, push the matching tag with a `v` prefix.

```sh
git tag v0.2.0
git push origin v0.2.0
```

[Desktop release](.github/workflows/release.yml) automatically publishes the macOS ARM64 and Linux AMD64 archives, the Linux Debian package and `SHA256SUMS` to [GitHub Releases](https://github.com/davidmonnom/obvizard/releases) after both builds pass.

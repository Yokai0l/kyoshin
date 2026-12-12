# Packaging & distribution

`kyoshin` ships as a single statically-linked binary (pure Go, `CGO_ENABLED=0`)
built by [GoReleaser](https://goreleaser.com). The source of truth is
[`.goreleaser.yaml`](../.goreleaser.yaml); releases are cut by
[`.github/workflows/release.yml`](../.github/workflows/release.yml).

## Supported platforms

Five targets, all static — no libc dependency, so a Linux build runs on glibc
and musl (Alpine) alike:

| OS       | `amd64` (x86-64)   | `arm64` (aarch64)      |
| -------- | ------------------ | ---------------------- |
| Linux    | ✓                  | ✓                      |
| macOS    | ✓ (Intel)          | ✓ (Apple Silicon)      |
| Windows  | ✓                  | — (not built)          |

Anything newer can run it: there is no runtime, VM, or shared-library
requirement. Kali and other Debian derivatives are just Linux `amd64`/`arm64` —
use the `.deb` or the Linux tarball below.

## Install

Until the first tagged release is published, use `go install` or build from
source. The other channels activate once a `v*` tag is pushed.

```sh
# Go toolchain (any platform)
go install github.com/Yokai0l/kyoshin/cmd/kyoshin@latest
```

```sh
# From source
git clone https://github.com/Yokai0l/kyoshin
cd kyoshin
go build -o kyoshin ./cmd/kyoshin
```

**macOS / Linux — Homebrew**

```sh
brew install Yokai0l/tap/kyoshin
```

**Windows — Scoop**

```sh
scoop bucket add Yokai0l https://github.com/Yokai0l/scoop-bucket
scoop install kyoshin
```

**Arch Linux — AUR**

```sh
yay -S kyoshin-bin
```

**Debian / Ubuntu / Kali — .deb**

```sh
# download kyoshin_<version>_linux_amd64.deb from the GitHub release, then:
sudo dpkg -i kyoshin_*_linux_amd64.deb
```

**Fedora / RHEL / openSUSE — .rpm**

```sh
sudo rpm -i kyoshin_*_linux_amd64.rpm
```

The `.deb`/`.rpm` and release archives install the man page, so `man kyoshin`
works after installation.

## Cutting a release

1. Update [`CHANGELOG.md`](../CHANGELOG.md) and commit.
2. Tag and push:

   ```sh
   git tag -a v1.0.0 -m "kyoshin 1.0.0"
   git push origin v1.0.0
   ```

3. The `release` workflow runs GoReleaser, which builds the five targets and
   opens a **draft** GitHub release (archives + `checksums.txt`). Review it and
   publish.

Dry-run locally without publishing anything:

```sh
go run github.com/goreleaser/goreleaser/v2@latest check
go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean
```

## Publishing secrets

The GitHub release itself needs only the built-in `GITHUB_TOKEN`. The package
managers push to *other* repositories, so each needs a secret in repo settings;
if a secret is missing, GoReleaser simply skips that channel.

| Channel        | Target repo / service                 | Secret                      |
| -------------- | ------------------------------------- | --------------------------- |
| Homebrew       | `Yokai0l/homebrew-tap`             | `HOMEBREW_TAP_GITHUB_TOKEN` |
| Scoop          | `Yokai0l/scoop-bucket`             | `SCOOP_GITHUB_TOKEN`        |
| AUR            | `aur.archlinux.org/kyoshin-bin.git`   | `AUR_KEY` (SSH private key) |
| `.deb`/`.rpm`  | attached to the GitHub release        | none                        |

The Homebrew/Scoop tokens are fine-grained PATs with write access to the tap and
bucket repos (the default `GITHUB_TOKEN` cannot push cross-repo).

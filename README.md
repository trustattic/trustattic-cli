# TrustAttic CLI

A command-line client for the TrustAttic Platform API.

## Install

**Homebrew** (macOS and Linux):

```bash
brew install trustattic/tap/trustattic-cli
```

**winget** (Windows) — *not yet available*; winget publishing is currently
disabled (`skip_upload: true` on the `winget:` block in `.goreleaser.yaml`)
pending a forked `microsoft/winget-pkgs` repo for the release token to push
from. See [Releasing](#releasing).

```powershell
winget install TrustAttic.CLI
```

**Install script** — downloads the latest release archive from GitHub,
verifies it against `checksums.txt`, and installs the binary
(`/usr/local/bin` if writable, otherwise `~/.local/bin`; on Windows,
`%LOCALAPPDATA%\trustattic\bin`, added to your user PATH):

```bash
curl -fsSL https://raw.githubusercontent.com/trustattic/trustattic-cli/master/install.sh | bash
```

```powershell
irm https://raw.githubusercontent.com/trustattic/trustattic-cli/master/install.ps1 | iex
```

```batch
curl -fsSL https://raw.githubusercontent.com/trustattic/trustattic-cli/master/install.cmd -o install.cmd && install.cmd && del install.cmd
```

Supported platforms: linux/amd64, linux/arm64, darwin/amd64, darwin/arm64,
windows/amd64.

## Build from source

```bash
make build          # -> dist/trustattic
```

## Usage

```bash
trustattic login --token <service-account-token>
trustattic whoami
trustattic use my-project                        # the project the commands below work in
trustattic project list
trustattic backup list --status AVAILABLE --backup-type disk
trustattic resource list --provider-kind aws --tag env:prod
trustattic schedule history <schedule-id>
trustattic backup get <backup-id> -o yaml
```

Every read is a `list` or a `get`:

| Command | Filters |
|---|---|
| `project list`, `project get [project]` | |
| `member list` | |
| `connection list`, `connection get <id>` | `--provider-kind`, `--status` |
| `resource list`, `resource get <id>` | `--provider-kind`, `--connection-id`, `--resource-type`, `--region`, `--provider-region`, `--tag`, `--has-backup-by-schedule-id`, `--status` |
| `schedule list`, `schedule get <id>`, `schedule history <id>` | `--status` |
| `backup list`, `backup get <id>` | `--schedule-id`, `--resource-id`, `--connection-id`, `--run-id`, `--backup-type`, `--status` |
| `restore list`, `restore get <id>` | `--backup-id`, `--restored-resource-id`, `--original-resource-id`, `--status` |
| `activity list` | `--project-id`, `--account-id`, `--token-id`, `--action`, `--kind`, `--from`, `--to` |
| `account list`, `token list` | `--type` (account), `--account-id` (token) |

Commands of a project take `--project`, or use the one set with `trustattic use`.
A filter is the API's own and can be repeated (`--status AVAILABLE --status FAILED`); `backup list --status` takes one value, as the API does.
A list returns every page, and `get <id>` of a connection, resource, schedule, backup or restore reads the whole list to find the item. Schedule history and tokens are not paged by the API
and are shown whole.

`-o table|json|yaml` picks the output: a table on a terminal, JSON when piped.
In a table, control characters from the API are removed; JSON and YAML keep the
data as the API sent it.

Exit codes: `0` done, `1` the API or the network failed, `2` wrong usage, `3` not
signed in, `4` no permission.

`TRUSTATTIC_API_URL` overrides the API base URL (default
`https://api.trustattic.com/api/v2`: the client does not add the `/api/v2` path
itself); `TRUSTATTIC_TOKEN` wins over the stored token, for CI.

## Development

```bash
make update-spec    # copy ../platform/api.yaml -> spec/api.yaml
make generate       # regenerate internal/client
make test           # unit tests, no Docker required
make test-integration # end-to-end test against real platform/cloudapi containers (needs Docker)
```

Never hand-edit `internal/client/client.gen.go`; change `spec/api.yaml` and run
`make generate`. The commands are in `internal/commands`; the paging and the lookup of an item
they share are in `internal/action`.

## Releasing

Releases are cut by pushing a tag; `.github/workflows/release.yml` runs
GoReleaser (`.goreleaser.yaml`), which cross-compiles the five targets,
attaches the archives plus `checksums.txt` to a GitHub Release, and updates
the Homebrew tap.

```bash
git tag vX.Y.Z && git push --tags
```

`prerelease: auto` is set, so a tag like `v0.2.0-rc1` is published as a
GitHub pre-release and does *not* become `releases/latest` — which is what
both install scripts resolve against.

Two repo secrets are needed beyond the automatic `GITHUB_TOKEN`:

- `HOMEBREW_TAP_GITHUB_TOKEN` — needs `repo` scope (classic) or fine-grained
  write access to `trustattic/homebrew-tap`, so GoReleaser can push the
  generated `Formula/trustattic-cli.rb`.
- `WINGET_GITHUB_TOKEN` — needs `public_repo` scope on whichever account will
  own the winget fork. Unused today: winget publishing is disabled via
  `skip_upload: true` because GoReleaser's `winget.repository` must be a fork
  you control (it pushes the manifest branch there as the PR HEAD) and it is
  still pointed at `microsoft/winget-pkgs`, which a normal PAT cannot write
  to. To enable: fork `microsoft/winget-pkgs` under the token's account,
  change `winget.repository.owner` to that fork's owner (leaving
  `pull_request.base` as `microsoft/winget-pkgs`), and drop `skip_upload`.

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

When a newer version is out, the header of the app says so, and a line after
a command or after the app gives the command that updates. The CLI asks GitHub for the latest release
at most once a day, only at a terminal and not in CI; `TRUSTATTIC_NO_UPDATE_CHECK=1`
turns it off.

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
trustattic overview                              # is the project protected?
```

Every read is a `list` or a `get`:

| Command | Filters |
|---|---|
| `project list`, `project get [project]` | |
| `member list` | |
| `connection list`, `connection get <id>` | `--provider-kind`, `--status` |
| `resource list`, `resource get <id>` | `--provider-kind`, `--connection-id`, `--resource-type`, `--region`, `--provider-region`, `--tag`, `--has-backup-by-schedule-id`, `--status` |
| `schedule list`, `schedule get <id>`, `schedule history <id>` | `--status` |
| `backup list`, `backup get <id>` | `--schedule-id`, `--resource-id`, `--connection-id`, `--run-id`, `--backup-type`, `--status`, `--held` |
| `restore list`, `restore get <id>` | `--backup-id`, `--restored-resource-id`, `--original-resource-id`, `--status` |
| `copy list <backup-id>` | |
| `notification list` | |
| `overview` | |
| `activity list` | `--project-id`, `--account-id`, `--token-id`, `--action`, `--kind`, `--from`, `--to` |
| `account list`, `token list` | `--type` (account), `--account-id` (token) |
| `permission list` | |

Commands of a project take `--project`, or use the one set with `trustattic use`.
A filter is the API's own and can be repeated (`--status AVAILABLE --status FAILED`); `backup list --status` takes one value, as the API does.
A list returns every page, and `get <id>` of a connection, resource, schedule, backup or restore reads the whole list to find the item. Schedule history and tokens are not paged by the API
and are shown whole.

## The app

`trustattic` without a command opens the app on the Home of your project: one row for each section, with its state and what is in it, and one line that says whether the project is protected. It looks like k9s: a header with the keys that work now, a framed table, and breadcrumbs.

| Key | Does |
|---|---|
| `Enter` | opens the details of the row; on Home it opens the section |
| `Esc`, `q` | goes back to the screen before; `:q` and `ctrl+c` quit |
| `:` | goes to a screen: `:resources`, or `:backups shop-dev` for another project. The names are shown and narrow as you type; `Enter` opens the completed one, `Tab` completes it to type on |
| `1` to `9` | switches to the numbered project |
| `R`, `B`, `T`, `H`, `P` | the resources, backups, restores, run history or copies of the row |
| `f` | filters by type, connection, region, tag or status, picked from lists; activity also by date |
| `/` | searches the loaded rows; `/connection=prod-aws` filters by a name |
| `n`, `e` | a new item, or an edit of the row; on resources `n` makes a schedule of the selected ones |
| `E` | edits a schedule as YAML in `$EDITOR` |
| `?` | every other key |

A schedule is made in a form: the resources by filters (Smart Select), by picking them, or all of the project; hourly, daily, weekly, monthly or a cron expression, with the next runs in UTC; how long backups are kept; and, where the connections can do it, a region that receives a copy of each backup and a bucket that receives database dumps. The form counts the resources the filters match while you pick.

A details page shows the item in words, with its links marked `›`: up and down move over them and `Enter` opens one. The page of a resource lists its latest backups, with its zones and the details of a disk or a bucket; the page of a schedule shows where it copies, the page of a backup the state of its copies in other regions, and the page of a keyless connection whose role AWS refuses shows how to fix the role. In read-only mode the keys that change something are greyed out. After an action the message line offers `v` to open what comes next, such as the history of a schedule you ran.

## Schedules

```bash
trustattic schedule create --name nightly --preset daily --tag env:prod \
  --backup-type database=db_snapshot --retention-days 30 --retention-amount 7
trustattic schedule create --all-resources --preset weekly --backup-type disk=snapshot --yes
trustattic schedule update <id> --region europe-west --retention-days 60
trustattic schedule update <id> --file patch.yaml
trustattic schedule update <id> --copy-region eu-central-1
```

Resources are chosen with `--connection`, `--region`, `--provider-region`, `--resource-type`, `--tag` and `--resource-id`, each repeatable. A schedule that chooses nothing is refused: `--all-resources` says that it is meant to back up the whole project, and asks first. The frequency is `--preset hourly|daily|weekly|monthly` or `--cron`, in UTC, and the question shows the next three runs. `--copy-region` copies each backup to another region of the provider and `--export-bucket` exports each database snapshot to a bucket; both cost money, and on `update` an empty value (`--copy-region ""`) removes them. A schedule that copies takes only backup types that can be copied, and one that exports only `DATABASE_SNAPSHOT`: give them with `--backup-type`; the form in the app picks them for you. `--file` (a path, or `-`) takes JSON or YAML in place of the flags; on `update` it is a merge patch, so what it leaves out stays and `null` removes a field. An update sends back every field the CLI does not know, and a paused schedule is not edited: `trustattic schedule resume <id>` first. In the app, `n` makes a schedule, `e` edits it in the same form, and `E` opens it as YAML in `$EDITOR`: that shows the difference, asks, reads the schedule again, and sends nothing when it changed in the meantime.

`-o table|json|yaml` picks the output: a table on a terminal, JSON when piped.
In a table, control characters from the API are removed; JSON and YAML keep the
data as the API sent it.

Actions on what exists:

| Command | Asks first |
|---|---|
| `connection check <id>` | no |
| `connection create`, `connection update <id>` | yes |
| `connection delete <id>` | yes: type the name |
| `schedule run <id>` | yes: it creates backups and costs money |
| `schedule pause <id>`, `schedule delete <id>` | yes |
| `schedule resume <id>` | no |
| `backup restore <id> [--advanced field=value]` | yes |
| `backup copy <id> --bucket <name>` | yes: it writes the backup to a bucket of yours and costs money |
| `backup hold <id> [--reason]` | yes: its storage goes on costing money; on a held backup it changes the reason |
| `backup release <id>` | yes: retention may delete the backup from its next run |
| `project update [project]` | yes |
| `member set <account-id>` | yes: it replaces the permissions |
| `member remove <account-id>` | yes: type the name |
| `member leave` | yes |
| `token revoke <id>` | yes: type the name |

Projects, members, accounts and tokens:

| Command | What it sends |
|---|---|
| `project create <name> [--logo-url]` | warns when a service account signs in: it becomes the project's only manager |
| `project update [project] [--name] [--logo-url]` | only the fields given |
| `member invite <email> --permission <name>...` | `member set <account-id> --permission <name>...` replaces them |
| `account create <name> --scope <slug>=<permission>,<permission>...` | a service account, with its permissions per project |
| `account update [account-id] [--name] [--email] [--scope ...]` | your own profile by default; a scope with no permissions clears that project |
| `token create --expire-at <2027-01-31 or RFC 3339> [--name] [--account-id]` | the key is in the answer and never again |

`permission list` shows the names a permission can have. Leaving a project needs `project/manage`, as the API says.
In the app, `n` makes a new item (on the members screen it invites), `e` edits the row (an edit of a project or of permissions asks yes or no), `l` leaves the project on the members screen, and `ctrl+d` removes a member or revokes a token; permissions and projects are picked from lists. A new token's key is shown once, and `c` copies it.

An action that asks needs `--yes`, or an answer at a terminal; without either it exits with `2`.
`--readonly` (or `TRUSTATTIC_READONLY=1`; any value that is not clearly off, such as `0` or `false`, turns it on) stops every change before a request is sent. `connection check` still runs: it reads the credentials and changes nothing you configured.
A write that times out says the result is unknown: look at the list before you try again.
A held backup is not deleted by retention until it is released; it can still be deleted in the cloud account. In the app, `h` on a backup holds or releases it after a yes, and `f` lists the held ones.
In the app, `c` on a backup asks for the bucket, warns about the cost and asks yes or no; `:copies` lists the copies of the backup named with `/backup_id=<id>`, and `:notifications` lists the project's problems, where Enter opens the screen of what a notification is about.
`trustattic overview` and the line at the top of the app's Home say whether the project is protected: a connection works, a schedule is enabled and reaches its connections, and no backup failed in the last 24 hours. They also show the open notifications, which do not decide it.
In the app, `Space` selects rows and an action then works on all of them: it asks you to type their number, runs four at a time, does not stop at an error, and ends with a list of what worked and what failed. `Esc` clears the selection.
A schedule that has run cannot be deleted; pause it. `--advanced` takes the API's own fields of a restore:
`name`, `zone`, `volume_type`, `kms_key_id`, `size_gb`, `iops`, `throughput_mibps` (disk) or `network_ref` (database).

Connections:

```bash
trustattic connection keyless                    # External ID, broker role and links that set up a keyless AWS role
trustattic connection create --provider-kind aws --name prod --role-arn <arn>
trustattic connection create --provider-kind aws --name prod --access-key-id AKIA... --secret-access-key-file ./secret
trustattic connection create --provider-kind gcp --name prod --json-key-file ./key.json
trustattic connection create --provider-kind azure --name prod --tenant-id ... --client-id ... --subscription-id ... --client-secret-file -
trustattic connection update <id> --name new-name
```

A secret has no flag, so it never lands in your shell history or in the process list: it is read from the
file named by `--secret-access-key-file`, `--client-secret-file` or `--json-key-file` (`-` is standard input), or typed hidden
when you run the command at a terminal. In the app, `n` on the connections screen opens the form and `e` edits the
connection under the cursor; the form offers the providers and the ways to sign in, and for keyless AWS shows a link that creates the role (click it, or `ctrl+o`; `ctrl+y` copies it).
After saving, the page of the connection shows what the access allows and what is missing.
A GCP key is sent as the key file itself, as the web UI does. `update` changes only what you give; a new credential needs all
the values of the provider.

Exit codes: `0` done, `1` the API or the network failed, `2` wrong usage or a missing `--yes`, `3` not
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

Every push to `master` is released once CI is green: the next minor version, or
the next patch when the merged pull request has the label `patch`. Set the label
before you merge. The version comes from the newest `vX.Y.Z` tag
(`scripts/next-version.sh`); when several pushes wait at once, the last one
releases them together. `.github/workflows/release.yml` makes the tag and runs
GoReleaser (`.goreleaser.yaml`), which cross-compiles the five targets,
attaches the archives plus `checksums.txt` to a GitHub Release, and updates
the Homebrew tap. If a release fails halfway, rerun
the job: it uploads the files again and updates the tap, unless a newer version is out.

For a major version or a pre-release, push the tag yourself:

```bash
git tag v2.0.0 && git push origin v2.0.0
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

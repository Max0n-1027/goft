# goft

[日本語](README-ja.md)

goft moves files between a local directory and an FTP, FTPS, SFTP or SMB server, or a second directory on the same machine, and verifies every file it moves. One process runs all the jobs in a YAML configuration, either as a service that keeps watching or once from the command line, and records what became of each file as JSON Lines.

```console
$ goft -c goft.yaml --run-once invoice-upload
goft invoice-upload  /data/out/invoice -> sftp://invoice-sftp/upload/invoice  (4 files, 3.4 MiB)
[2/4] archive.dat                                 2.0 MiB  skipped     0.0s  size_limit
[1/4] 2026-08/invoice_202608_03.csv                  17 B  ok          0.0s
[4/4] invoice_202608_02.csv                     625.0 KiB  ok          0.0s
[3/4] invoice_202608_01.csv                     830.1 KiB  ok          0.0s
4 files: 3 transferred (1.4 MiB), 1 skipped, 0 failed  in 3.0s
```

## What goft does with a file

1. **Waits until it is finished.** A file is taken only once its size and modification time have stopped changing.
2. **Writes it under a temporary name**, `<name>.goft.tmp`, at the destination.
3. **Verifies it.** By default the copy is read back and its xxHash compared with what was sent.
4. **Renames it onto its real name.** A program watching the destination never sees a partial file under a real name, even if goft is killed part way.
5. **Tidies up the source**, if asked: leaves it, deletes it or moves it, and only after the steps above succeeded.
6. **Records the outcome**, with the hash of both sides, whether the file was sent, skipped or failed.

A job can also [keep a copy in step](docs/sync.md) with its source, as `rsync --times --delete` does.

## Install

Download the archive for your platform from the [releases page](https://github.com/Max0n-1027/goft/releases), unpack it and put the binary on your `PATH`. It is a single static binary for Linux, macOS and Windows, on amd64 and arm64.

```bash
version=vX.Y.Z    # the release you downloaded
sha256sum -c SHA256SUMS --ignore-missing
tar xzf goft_${version}_linux_amd64.tar.gz
sudo install goft_${version}_linux_amd64/goft /usr/local/bin/
```

With Go 1.25 or later you can install from source instead:

```bash
go install github.com/Max0n-1027/goft@latest
```

## Quick start

Describe the job in `goft.yaml`. This one sends the CSV files in a directory to an SFTP server, signing in with the keys `ssh` would use:

```yaml
jobs:
  - name: invoice-upload
    direction: send             # local to remote; recv is remote to local
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: sftp.example.com
      user: uploader
      path: /upload/invoice
    include: ["*.csv"]
```

The server's host key has to be in `~/.ssh/known_hosts` already; connecting once with `ssh` puts it there.

Check the configuration and the connection. Nothing is transferred:

```bash
goft -c goft.yaml test
```

See what would be sent, then send it:

```bash
goft -c goft.yaml --run-once invoice-upload --dry-run
```

```bash
goft -c goft.yaml --run-once invoice-upload
```

Without `--run-once`, goft runs every enabled job and keeps watching until it is stopped. A job with a `schedule`, such as `"0 2 * * 1-5"`, runs [at set times](docs/schedule.md) instead:

```bash
goft -c goft.yaml
```

[goft.example.yaml](goft.example.yaml) is an annotated configuration to copy from, and [Running as a service](docs/service.md) covers systemd and the Windows service.

## Commands

| Command | What it does |
|---|---|
| `goft` | Runs every enabled job until stopped |
| `goft --run-once NAME` | Runs one job once; repeat the flag for several |
| `goft --dry-run` | Lists what would be transferred or deleted, without doing it |
| `goft test [NAME...]` | Checks the configuration and each job's connection |
| `goft jobs [NAME...]` | Lists the configured jobs, or shows the settings of the named ones |
| `goft schema` | Prints the JSON Schema of the configuration, for an editor |
| `goft completion SHELL` | Prints a completion script for bash, zsh, fish or PowerShell |
| `goft version` | Prints the version |

The exit status is 0 when everything went through, 1 when a file failed, and 2 when a run could not start or finish. [Commands and output](docs/commands.md) has the details.

## Protocols

| `protocol` | Default port | Credentials, besides the configuration |
|---|---|---|
| `sftp` | 22 | `~/.ssh/config`, ssh-agent, `~/.ssh` keys |
| `ftp` | 21 | `~/.netrc` |
| `ftps` | 21, or 990 with `implicit_tls` | `~/.netrc` |
| `smb` | 445 | none |
| `local` | none | none needed |

On Windows, the Credential Manager can supply the user name and password for any of the servers. Any value may also be written as `${NAME}` and taken from the environment, so no password needs to be in the file.

## Documentation

| Page | |
|---|---|
| [Configuration](docs/configuration.md) | Every setting with its default, how the file is found and checked, editor support, upgrading |
| [Commands and output](docs/commands.md) | Commands, flags, exit status, what the console shows |
| [Running as a service](docs/service.md) | systemd, Windows, locks, stopping |
| [Running at set times](docs/schedule.md) | Cron expressions, and using cron, systemd timers or the Windows Task Scheduler |
| [How a file is transferred](docs/transfer.md) | Which files are chosen, verification, renaming, retries |
| [Keeping a copy in step](docs/sync.md) | `on_exists: update` and `delete_extraneous` |
| [Connecting to a server](docs/connections.md) | Credentials, FTP, FTPS, SMB, local copies, timeouts, bandwidth |
| [SFTP](docs/sftp.md) | Keys, ssh-agent, host keys, `~/.ssh/config` |
| [The log](docs/logging.md) | Records, fields, levels, rotation, queries |
| [Troubleshooting](docs/troubleshooting.md) | Symptoms, causes and remedies |
| [Development](docs/development.md) | Building, testing, releasing |

`go doc github.com/Max0n-1027/goft` shows a summary of the command, and `go doc ./internal/...` in a checkout documents each package.

## Limits worth knowing

- goft polls; it does not subscribe to file system events. With the default settings a finished file is picked up within 5 to 10 seconds.
- Only regular files are transferred. Symbolic links, devices and the like are ignored.
- Permissions and ownership are not copied. The modification time is copied only with `on_exists: update`.
- A transfer that breaks off starts again from the beginning of the file.
- `ProxyJump` and `ProxyCommand` in `~/.ssh/config` are not supported.

## License

[MIT](LICENSE)

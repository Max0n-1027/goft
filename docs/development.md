# Development

[日本語](development-ja.md) · [Documentation](README.md)

goft needs Go 1.25 or later and nothing else. It is pure Go, so it can be built for any platform from any platform.

## Layout

| Path | What it holds |
|---|---|
| `main.go`, `doc.go` | The entry point, and the text of `go doc` |
| `cmd` | The command line, the service, and the Windows service |
| `internal/config` | Reading, checking and describing the configuration |
| `internal/engine` | The transfer cycle: planning, workers, retries, deleting |
| `internal/scan` | Choosing files and waiting until they are finished |
| `internal/schedule` | Reading cron expressions and finding the next run |
| `internal/fsys` | One file system interface over local directories and every protocol, with credentials, timeouts and bandwidth |
| `internal/verify`, `internal/postact`, `internal/lock` | Verification, what happens to the source afterwards, the locks on jobs and logs |
| `internal/logging`, `internal/console`, `internal/i18n` | The JSON log, the console output, the translations |
| `internal/sftptest`, `internal/ftptest`, `internal/nettest` | Servers for the tests |
| `schema` | The JSON Schema, which is embedded in the binary |

The packages are documented with `go doc`, for example:

```bash
go doc ./internal/engine
```

## Testing

```bash
go test -race ./...
```

This needs no server and no network: SFTP, FTP and FTPS servers run inside the tests. The same tests run on Linux, macOS and Windows; those for one platform only are built or run there alone.

There is no such server for SMB. A live suite covers it, and the behaviour of real servers for the other protocols. Point it at a directory it may write to:

```bash
GOFT_LIVE_PROTOCOL=sftp GOFT_LIVE_HOST=server GOFT_LIVE_USER=user GOFT_LIVE_PASSWORD=secret GOFT_LIVE_PATH=/home/user/goft-test GOFT_LIVE_KNOWN_HOSTS=$HOME/.ssh/known_hosts go test -count=1 ./internal/fsys -run Live -v
```

| Variable | |
|---|---|
| `GOFT_LIVE_PROTOCOL` | `sftp`, `ftp`, `ftps` or `smb` |
| `GOFT_LIVE_HOST`, `GOFT_LIVE_PORT`, `GOFT_LIVE_PATH` | The server and the directory |
| `GOFT_LIVE_USER`, `GOFT_LIVE_PASSWORD` | The account |
| `GOFT_LIVE_KNOWN_HOSTS` | For `sftp` |
| `GOFT_LIVE_CA_FILE`, `GOFT_LIVE_IMPLICIT_TLS` | For `ftps` |
| `GOFT_LIVE_SHARE`, `GOFT_LIVE_DOMAIN` | For `smb` |

goft has been tested this way against OpenSSH, vsftpd and Samba.

Two tests change the Windows machine they run on, and so run only when asked. The second needs an administrator:

```powershell
$env:GOFT_WINCRED_TEST = 1; go test -count=1 ./internal/fsys -run Credential -v
$env:GOFT_EVENTLOG_TEST = 1; go test -count=1 ./cmd -run EventSource -v
```

## Building and releasing

```bash
go build .
```

`build.sh` builds for every platform, or for those named, into `build/<os>/<arch>/`, and stamps the version. `package.sh` does the same and packs the archives and `SHA256SUMS` into `dist/`. Both explain themselves with `--help`.

```bash
VERSION=v1.0.0 ./package.sh linux/amd64 windows/amd64
```

On GitHub, `.github/workflows/release.yml` runs gofmt, go vet and the tests, and then publishes what `package.sh` builds:

- a `v*` tag becomes a release;
- each push to `main` becomes a prerelease called `main-<date>-<commit>`. The five most recent are kept.

## Changing the configuration or the messages

A new setting belongs in `internal/config`, in `schema/goft.schema.json` and in [Configuration](configuration.md). The tests compare the first two.

Text for a person is written in English in the code, and its Japanese translation is added to `internal/i18n/ja.go`. A test fails when one is missing. The log is never translated.

## The documentation

Every page is written in English and translated into Japanese (`-ja`). Change both together.

The sample output is captured, not typed. These tests write it to a directory:

```bash
mkdir -p /tmp/sample/en /tmp/sample/ja
```

```bash
GOFT_LOG_SAMPLE=/tmp/sample/en go test ./cmd -run TestGenerate -count=1
```

```bash
GOFT_LOG_SAMPLE=/tmp/sample/ja GOFT_SAMPLE_LANG=ja go test ./cmd -run TestGenerate -count=1
```

The output of `goft jobs`, the service's log and the interrupted run were captured by hand.

The ordinary tests check that the YAML examples follow the schema and that quoted log records belong to their cycles.

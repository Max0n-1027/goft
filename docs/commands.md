# Commands and output

[日本語](commands-ja.md) · [Documentation](README.md)

## Commands

| Command | What it does |
|---|---|
| `goft` | Runs every enabled job until stopped. See [Running as a service](service.md). |
| `goft --run-once NAME` | Runs one job for one cycle and exits. Repeat the flag to run several in that order. |
| `goft --dry-run` | Lists what would be transferred or deleted, without doing it: for the jobs named with `--run-once`, or for every enabled job |
| `goft jobs [NAME...]` | Checks the configuration and lists the jobs, or shows the settings of the named ones |
| `goft test [NAME...]` | Checks the configuration, then connects as each named job would, or as every enabled job |
| `goft schema` | Prints the JSON Schema of the configuration |
| `goft completion SHELL` | Prints a completion script for `bash`, `zsh`, `fish` or `powershell`. `goft completion SHELL --help` says how to load it. |
| `goft version` | Prints the version, commit and build date |
| `goft help [COMMAND]` | Prints help, as `--help` does |

| Flag | Meaning |
|---|---|
| `-c`, `--config PATH` | The configuration file. See [where goft looks](configuration.md#where-goft-looks) without it. |
| `--log-level LEVEL` | Use this level in place of every `log.level` in the configuration |
| `--console`, `--no-console` | Turn the console output on or off |
| `--lang en\|ja` | The language to speak |
| `--run-once NAME`, `--dry-run` | As above. These two go with `goft` itself, the others with any command. |

## Exit status

| Status | Meaning |
|---|---|
| 0 | Everything went through. This includes finding nothing to do, and a service that was stopped. |
| 1 | The run finished, but a file failed, or a deletion failed or was refused by `max_delete` |
| 2 | The run could not start or finish: a mistake in the configuration or on the command line, no connection, a job or a log file another process is using, or an interruption |

With several jobs, the worst status counts. `goft test` exits with 2 if any job cannot be used as configured.

## Running a job once

`--run-once` runs a job even when it has `enabled: false`. A name that is not configured stops the command before any job runs. When several jobs are named, one that fails does not keep the next from running.

goft looks at the source twice, `stable_duration` apart, and transfers the files that did not change in between. A run therefore takes at least that long when there is anything to look at.

```console
goft invoice-upload  /data/out/invoice -> sftp://invoice-sftp/upload/invoice  (4 files, 3.4 MiB)
[2/4] archive.dat                                 2.0 MiB  skipped     0.0s  size_limit
[1/4] 2026-08/invoice_202608_03.csv                  17 B  ok          0.0s
[4/4] invoice_202608_02.csv                     625.0 KiB  ok          0.0s
[3/4] invoice_202608_01.csv                     830.1 KiB  ok          0.0s
4 files: 3 transferred (1.4 MiB), 1 skipped, 0 failed  in 3.0s
```

Each line shows the file's position in the list, its name, size, outcome and time, and the reason for a skip or failure. With more than one worker the lines appear in the order the files finish. The arrow is `<-` for a `recv` job.

Run again, the same job finds everything in place:

```console
goft invoice-upload  /data/out/invoice -> sftp://invoice-sftp/upload/invoice  (4 files, 3.4 MiB)
[2/4] archive.dat                                 2.0 MiB  skipped     0.0s  size_limit
[1/4] 2026-08/invoice_202608_03.csv                  17 B  skipped     0.0s  already_exists
[3/4] invoice_202608_01.csv                     830.1 KiB  skipped     0.0s  already_exists
[4/4] invoice_202608_02.csv                     625.0 KiB  skipped     0.0s  already_exists
4 files: 0 transferred (0 B), 4 skipped, 0 failed  in 3.0s
```

A run that finds no file at all prints nothing and exits with 0.

Ctrl+C lets the files under way finish and starts no more:

```console
goft statement-upload  /data/out/statement -> /backup/statement  (3 files, 6.0 MiB)
[1/3] part-1.dat                                  2.0 MiB  ok          1.9s
3 files: 1 transferred (2.0 MiB), 0 skipped, 0 failed, 2 not started  interrupted after 2.9s
goft: job "statement-upload": interrupted before the run was complete
```

## Looking before running: `--dry-run`

```console
goft invoice-upload  /data/out/invoice -> sftp://invoice-sftp/upload/invoice  (dry-run)
  2026-08/invoice_202608_03.csv                  17 B
  archive.dat                                 2.0 MiB
  invoice_202608_01.csv                     830.1 KiB
  invoice_202608_02.csv                     625.0 KiB
4 files, 3.4 MiB would be transferred (nothing was sent)
```

A dry run reads the source, waits for files to settle, and stops there. Two things follow:

- It does not know what is at the destination, so it also lists files that `on_exists: skip` or `max_file_size_mb` would skip. A job with `on_exists: update` or `delete_extraneous` is the exception: it [reads the destination too](sync.md#before-the-first-run), so it leaves out unchanged files and lists the deletions.
- It writes to the job's log and takes [the same locks](service.md#locks) as any run. While the service is running the job, or writing to the same log file for another one, a dry run is refused.

## Checking a job: `goft test`

```console
config        /etc/goft/goft.yaml                                OK

job           invoice-upload                                     send
local         /data/out/invoice                                  OK  readable and writable
resolve       host = invoice-sftp                                (yaml)
resolve       port = 22                                          (yaml)
resolve       user = uploader                                    (yaml)
resolve       password = REDACTED                                (yaml)
resolve       private_key = /home/svc-transfer/.ssh/id_ed25519   (default)
resolve       known_hosts = /home/svc-transfer/.ssh/known_hosts  (yaml)
connect       sftp://invoice-sftp:22/upload/invoice              OK
send (write)  writable                                           OK
```

| Line | What was checked |
|---|---|
| `config` | Each configuration file was read and is valid |
| `job` | The job the lines below belong to |
| `warning` | Something that does not stop the job but deserves a look |
| `local` | The local directory can be read, and written to if the job needs to |
| `resolve` | A connection setting, and where it came from: `yaml`, `ssh_config`, `netrc`, `credential_manager`, `env` or `default`. Passwords are never shown. |
| `connect` (`remote` for `protocol: local`) | The connection was opened, signing in included |
| `send (write)` | A `send` job can write to the destination |
| `send (times)` | With `on_exists: update`, the destination keeps the modification times it is given |
| `recv (list)` | A `recv` job can list the source |
| `recv (delete)` | With `post_action: delete`, a `recv` job can write to the source directory, which deleting takes |

Writing is tested by creating a directory called `.goft-test-<pid>` and removing it again; `send (times)` uses an empty file. A destination that does not exist yet is not a failure: goft creates it on the first transfer, and here tests the nearest directory above it that does exist.

`goft test` takes no lock and writes no log, so it can be used while the service is running.

## Listing the jobs: `goft jobs`

```console
NAME             DIRECTION  STATE     SCHEDULE     NEXT RUN          FROM -> TO
invoice-upload   send       enabled   5s           -                 /data/out/invoice -> sftp://invoice-sftp/upload/invoice
report-download  recv       enabled   1m0s         -                 ftp://report-ftp/outgoing -> /data/in/report
report-upload    send       enabled   0 2 * * 1-5  2026-12-28 02:00  /data/out/report -> sftp://report-sftp/upload/report
invoice-archive  send       disabled  5s           -                 /data/done/invoice -> /backup/invoice
```

The service runs a job every `poll_interval`, or at the times its [`schedule`](schedule.md) gives. `NEXT RUN` is for the latter.

### The settings of a job: `goft jobs NAME`

With one or more jobs named, `goft jobs` shows the settings they run with, whether a job is enabled or not. This is `goft jobs report-upload`:

```console
jobs:
  # /etc/goft/goft.yaml
  # next run: 2026-12-28 02:00
  - name: report-upload
    direction: send
    enabled: true                          # default
    local:
      path: /data/out/report
    remote:
      protocol: sftp
      host: report-sftp
      path: /upload/report
      user: report
      password: REDACTED
      use_ssh_agent: true                  # default
      insecure_skip_host_key_check: false  # default
      use_ssh_config: true                 # default
      connect_timeout: 30s                 # default
      io_timeout: 5m0s                     # default
      bandwidth_limit_mibs: 0              # default
    recursive: false                       # default
    include: ['*']                         # default
    exclude: ['*.tmp', '*.part', .*]       # default
    max_file_size_mb: 0                    # default
    schedule: 0 2 * * 1-5
    stable_duration: 3s                    # default
    workers: 1                             # default
    verify: hash                           # default
    on_exists: skip                        # default
    post_action: none                      # default
    remove_empty_dirs: false               # default
    delete_extraneous: false               # default
    max_delete: 0                          # default
    retry:
      max_attempts: 3                      # default
      interval: 2s                         # default
      backoff: 2                           # default
    log:
      level: info                          # default
      rotation: size                       # default
      max_size_mb: 100                     # default
      max_backups: 7                       # default
      max_age_days: 30                     # default
      compress: true                       # default
```

- The first line under `jobs:` is the file the job is written in. A scheduled job that is enabled has its next run below it.
- `# default` marks a setting the file leaves out. `# --log-level` marks a level that comes from the command line.
- A `${NAME}` is replaced by its value, and paths are absolute.
- A password or a passphrase is shown as `REDACTED`. Everything else can be copied into a configuration as it is.
- A setting that is neither written nor has a fixed default is not shown, such as `move_to`. Neither is what goft looks up when it connects, for instance in `~/.ssh/config`: [`goft test`](#checking-a-job-goft-test) shows that.

## Console output

The console output is for a person watching. The [log](logging.md) is the record.

| | Console output |
|---|---|
| `--run-once` | On, unless `--no-console` |
| `--dry-run` | Always on |
| `goft` as a service | Off, unless `--console` |

With `--console`, the service prints a job's cycle in one piece once the cycle is over, and only when something was transferred, deleted or went wrong. Silence means there was nothing to do.

`log.level` decides how much is shown:

| Level | Console output |
|---|---|
| `error` | Failures and the summary |
| `warn` | Also files over `max_file_size_mb` |
| `info` | Also a line for each other file |
| `debug` | Also the hash of each copy and the transfer rate, on the same lines |

Outcomes are coloured on a terminal only. When a job has no `log.path`, its log goes to stderr while the console output is on, so the two can be separated:

```bash
goft --run-once invoice-upload 2>/dev/null    # the console output
```

```bash
goft --run-once invoice-upload >/dev/null     # the log
```

Both are written in UTF-8. A Windows console set to a regional code page garbles names outside ASCII; `chcp 65001` or Windows Terminal shows them properly.

## Language

goft speaks English or Japanese in its console output, `goft test`, help and error messages. The first of these that is set decides:

1. `--lang en` or `--lang ja`
2. the `GOFT_LANG` environment variable, `en` or `ja`
3. the locale: `LANGUAGE`, `LC_ALL`, `LC_MESSAGES`, `LANG`
4. on Windows, the display language of the account

Japanese is used when that says Japanese, English otherwise. Any other value in `--lang` or `GOFT_LANG` is an error. The log is always in English, so that a search does not depend on who started the job.

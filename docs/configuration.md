# Configuration

[日本語](configuration-ja.md) · [Documentation](README.md)

goft reads one YAML file, and any job files it names. This page lists every setting. [goft.example.yaml](../goft.example.yaml) shows most of them in use.

## Where goft looks

`--config` (`-c`) names the file. Without it, goft takes the first of these that exists:

1. `goft.yaml` in the current directory
2. `goft/goft.yaml` in the user's configuration directory: `~/.config` on Linux (or `$XDG_CONFIG_HOME`), `~/Library/Application Support` on macOS, `%AppData%` on Windows
3. `/etc/goft/goft.yaml`, or `%ProgramData%\goft\goft.yaml` on Windows

The configuration is read once, at startup. Restart the service to apply a change.

## The shape of the file

```yaml
# /etc/goft/goft.yaml
service:                        # what belongs to the process
  log:
    path: /var/log/goft/goft.log

job_files:                      # more jobs, from other files
  - jobs.d/*.yaml

jobs:                           # the jobs
  - name: invoice-upload
    direction: send
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: invoice-sftp
      path: /upload/invoice
    post_action: move
    move_to: /data/done/invoice
```

A job file holds a `jobs:` list and nothing else:

```yaml
# /etc/goft/jobs.d/report.yaml
jobs:
  - name: report-download
    direction: recv
    local:
      path: /data/in/report
    remote:
      protocol: ftp
      host: report-ftp
      path: /outgoing
    poll_interval: 1m
```

## Writing values

- **Setting names are lower case.** One that goft does not have is an error, not ignored.
- **A duration needs a unit**: `30s`, `5m`, `1h30m`. The units are `ns`, `us`, `ms`, `s`, `m` and `h`. Only `0` may go without.
- **Text that looks like a number or a boolean needs quotes**: `password: "1234"`.
- **A list is a list even with one item**: `include: ["*.csv"]`.
- **A section may be left empty, a setting may not.** `retry:` with nothing under it means the defaults; `port:` with nothing after it is an error.
- **`${NAME}` is replaced from the environment**, in any value of any file. A variable that is not set is an error; one set to nothing is accepted. A `$` without braces is an ordinary character, and variables in comments are ignored.
- **A relative path is resolved against the directory of the file it is written in**, not the directory goft was started from. `~` is expanded in `private_key`, `known_hosts` and `ssh_agent`, and nowhere else.

## Settings

### Top level

| Setting | Default | Meaning |
|---|---|---|
| `service.log` | see [Log](#log) | The log of the service itself: starting, stopping, a start that failed |
| `service.lock_dir` | see [Locks](service.md#locks) | The directory for the lock files that keep two processes from running one job or writing one log file |
| `job_files` | none | One file name or a list of them. A pattern with `*`, `?` or `[` may match nothing; a plain name must exist. Only what is written here counts as a pattern, not the directory it is resolved against. A file matched twice is read once. |
| `jobs` | none | The list of jobs. At least one job is needed, here or in a job file. |

### Job

| Setting | Default | Meaning |
|---|---|---|
| `name` | **required** | Names the job in the log and on the command line. Unique, ignoring case. |
| `direction` | **required** | `send` (local to remote) or `recv` (remote to local) |
| `enabled` | `true` | `false` keeps the job out of the service. It can still be run with `--run-once`. |
| `local.path` | **required** | The directory on this machine. It must exist, for either direction. |
| `remote` | **required** | The other side; see [Remote](#remote) |

Which files take part ([details](transfer.md#choosing-files)):

| Setting | Default | Meaning |
|---|---|---|
| `recursive` | `false` | Also look into subdirectories |
| `include` | `["*"]` | A file name has to match one of these patterns |
| `exclude` | `["*.tmp", "*.part", ".*"]` | ... and none of these. A directory that matches is skipped whole. |
| `max_file_size_mb` | `0` | Skip files larger than this many MiB. 0 is no limit. |
| `stable_duration` | `3s` | How long a file must stay unchanged before it is taken. 0 turns the check off, with a warning. |
| `poll_interval` | `5s` | The pause between cycles of the service |
| `schedule` | none | Run at set times instead of every `poll_interval`: a cron expression such as `"0 2 * * 1-5"`. See [Running at set times](schedule.md). |
| `workers` | `1` | How many files to transfer at once. Each worker has its own connection. |

What happens to each file ([details](transfer.md)):

| Setting | Default | Meaning |
|---|---|---|
| `verify` | `hash` | `hash` reads the copy back and compares xxHash; `length` compares sizes; `none` checks nothing |
| `on_exists` | `skip` | What to do when the name is taken: `skip`, `overwrite` or `update` |
| `post_action` | `none` | What to do with the source afterwards: `none`, `delete` or `move` (`send` only) |
| `move_to` | none | Where `move` puts the source. Required for `move`; must be outside `local.path`. |
| `remove_empty_dirs` | `false` | Remove source subdirectories the job has emptied. Needs `post_action: delete` or `move`. |
| `delete_extraneous` | `false` | Delete what the destination has and the source does not. Needs `post_action: none`. See [Keeping a copy in step](sync.md). |
| `max_delete` | `0` | Delete nothing in a cycle that would delete more files than this. 0 is no limit, with a warning. |

Trying again after a failure ([details](transfer.md#failures-and-retries)):

| Setting | Default | Meaning |
|---|---|---|
| `retry.max_attempts` | `3` | Attempts per file, the first one included. 1 turns retrying off. |
| `retry.interval` | `2s` | The wait before the second attempt |
| `retry.backoff` | `2.0` | What each further wait is multiplied by. At least 1. |

### Remote

| Setting | Default | Protocols | Meaning |
|---|---|---|---|
| `protocol` | **required** | | `sftp`, `ftp`, `ftps`, `smb` or `local` |
| `host` | **required** | not `local` | Host name or address. For `sftp` it may be a `Host` alias in `~/.ssh/config`. |
| `port` | the protocol's | not `local` | 22 for sftp, 21 for ftp and ftps, 990 for ftps with `implicit_tls`, 445 for smb |
| `path` | **required** | all | The directory on the other side. For `smb`, relative to the share. |
| `user`, `password` | see [Credentials](connections.md#credentials) | not `local` | |
| `private_key` | see [Keys](sftp.md#keys) | `sftp` | The key file to sign in with. When it is set, no other key is offered. |
| `private_key_passphrase` | none | `sftp` | Its passphrase, unless ssh-agent holds the key |
| `use_ssh_agent` | `true` | `sftp` | Take keys from ssh-agent |
| `ssh_agent` | see [ssh-agent](sftp.md#ssh-agent) | `sftp` | The agent's socket, or on Windows its named pipe |
| `known_hosts` | `~/.ssh/known_hosts` | `sftp` | Where the server's host key is looked up |
| `insecure_skip_host_key_check` | `false` | `sftp` | Accept any host key, with a warning |
| `use_ssh_config` | `true` | `sftp` | Fill in settings from `~/.ssh/config` |
| `ssh_config_file` | none | `sftp` | Read this file instead of the default ones |
| `use_netrc` | `true` | `ftp`, `ftps` | Fill in `user` and `password` from `~/.netrc` |
| `netrc_file` | see [netrc](connections.md#netrc) | `ftp`, `ftps` | Read this file instead of the default one |
| `implicit_tls` | `false` | `ftps` only | Speak TLS from the first byte, instead of asking for it with `AUTH TLS` |
| `ca_file` | the system's CAs | `ftps` only | A PEM file of the certificates to trust instead of the system's |
| `use_credential_manager` | `true` | not `local` | On Windows, fill in `user` and `password` from the Credential Manager |
| `credential_target` | `goft:<protocol>://<host>` | not `local` | The name of the Credential Manager entry |
| `share` | **required** | `smb` | The name of the share |
| `domain` | none | `smb` | The domain or workgroup of the user |
| `case_insensitive` | see [Upper and lower case](connections.md#upper-and-lower-case) | all | Whether the remote side treats `A.csv` and `a.csv` as one name |
| `connect_timeout` | `30s` | not `local` | How long opening a connection may take, signing in included |
| `io_timeout` | `5m` | not `local` | How long a connection may move no data before it is dropped. 0 turns it off. |
| `bandwidth_limit_mibs` | `0` | all | The most file data to move per second, in MiB/s, for the whole job. 0 is no limit; otherwise at least 0.001. |

"Only" marks settings that are refused with any other protocol. With `protocol: local`, `host`, `port`, `user`, `password` and `share` are refused as well.

### Log

The same settings serve `service.log` and each job's `log`. [The log](logging.md) explains them.

| Setting | Default | Meaning |
|---|---|---|
| `path` | none | The log file. Without one the log goes to stdout, or to stderr while the console output is on. The Windows service requires one. |
| `level` | `info` | `debug`, `info`, `warn` (or `warning`) or `error`. It governs the console output too. |
| `fields` | all but `rate_mibs` | Which fields a file's record carries: `src`, `dst`, `protocol`, `bytes`, `duration_ms`, `verify`, `result`, `reason`, `error`, `hash_src`, `hash_dst`, `attempt`, `rate_mibs` |
| `rotation` | `size` | Start a new file by `size`, or also `daily` or `monthly` |
| `max_size_mb` | `100` | The size at which a new file is started, in MiB. 0 means 100. |
| `max_backups` | `7` | How many old files to keep. 0 keeps them all. |
| `max_age_days` | `30` | How many days to keep them. 0 keeps them for good. |
| `compress` | `true` | Compress old files with gzip |

## What is checked at startup

Every command that reads the configuration checks all of it, and one mistake stops goft before any job starts. `goft jobs` is the quickest way to check a file after editing it, and [`goft jobs NAME`](commands.md#the-settings-of-a-job-goft-jobs-name) shows every setting a job then runs with, the defaults included.

**1. Each file against the [JSON Schema](../schema/goft.schema.json).** Unknown settings, wrong types, values that are not among the choices, and missing required settings are reported together, with their line numbers. For this file:

```yaml
# goft.yaml, with five mistakes
jobs:
  - name: invoice-upload
    direction: send
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: invoice-sftp
      path: /upload/invoice
      port: "22"
    include: "*.csv"
    poll_interval: 5
    post_acton: move
    move_to: /data/done/invoice
    log:
      level: INFO
```

goft reports:

```console
goft: invalid configuration /etc/goft/goft.yaml:
line 11: job invoice-upload: remote.port must be an integer, not a string
line 12: job invoice-upload: include must be a list, not a string
line 13: job invoice-upload: poll_interval must be a duration such as 30s, 5m or 1h30m, not 5
line 14: job invoice-upload: post_acton is not a setting (did you mean post_action?)
line 17: job invoice-upload: log.level "INFO" is invalid (debug | info | warn | warning | error)
```

**2. Each job on its own**, once `${NAME}` has been replaced:

- `local.path` exists and is a directory.
- Every pattern in `include` and `exclude` is well formed. `[a` is not, since the `]` is missing.
- `schedule` is a cron expression that comes due at some time.
- `post_action: move` is on a `send` job, and `move_to` is outside `local.path`.
- `remove_empty_dirs` comes with `post_action: delete` or `move`.
- `on_exists: update` and `delete_extraneous` come with `post_action: none`, and `max_delete` with `delete_extraneous`.
- With `protocol: local`, neither directory is inside the other.

**3. The jobs against each other.** goft refuses:

- two jobs with the same name, ignoring case;
- two enabled jobs that take files from the same directory, or from one inside the other, when either deletes or moves its source files;
- two enabled jobs that write to the same directory, or to one inside the other, when either has `delete_extraneous`;
- a `move_to` in a directory where another enabled job has `delete_extraneous`, which would delete what was moved there;
- a log file among the files that a job deletes or moves. Keep it elsewhere, or leave it out with `exclude`;
- enabled jobs that pass files round in a loop;
- a log file shared by jobs, or by a job and the service, with different rotation settings.

A server is compared by the name in `host`, so goft does not notice that an alias and an address are the same machine. Directories that differ only in case are the same one over `smb` and wherever `case_insensitive: true` is set.

**Warnings** do not stop goft. They appear in the job's log and in `goft test`: `stable_duration: 0`, `insecure_skip_host_key_check`, `remove_empty_dirs` without `recursive`, and `delete_extraneous` without `max_delete`.

goft cannot tell whether a well-formed pattern is the one you meant. `--dry-run` shows what it selects.

## Checking the file in an editor

An editor that understands JSON Schema can complete setting names, show their descriptions and mark mistakes as you type. Save the schema of the goft you run:

```bash
goft schema > goft.schema.json
```

It is also in every release archive and in the repository, as `schema/goft.schema.json`. It serves the main file and the job files alike.

- **VS Code** with Red Hat's YAML extension, and other editors that use yaml-language-server: put this on the first line of the file. The path is relative to the file.

  ```yaml
  # yaml-language-server: $schema=goft.schema.json
  ```

- **JetBrains IDEs**: *Settings | Languages & Frameworks | Schemas and DTDs | JSON Schema Mappings*. Add the file and choose version 7.

## Upgrading

Run `goft -c goft.yaml jobs` with the new version before restarting the service. It reports what has to change in the file.

**From before v0.3.** A file described one job, and the command chose the direction. Move its settings under `jobs:`, as an item with a `name` and a `direction`.

| Before | Now |
|---|---|
| `goft send -c job.yaml`, `goft recv -c job.yaml` | `goft --run-once NAME`, with `direction` in the job |
| `goft serve send -c job.yaml` | `goft`, which runs every enabled job |
| `--log-file` | `log.path` in the job |
| Relative paths from the working directory | Relative paths from the directory of the file |

**From v0.3.** The JSON Schema refuses what used to be ignored or converted:

| Written as | v0.3 | Now |
|---|---|---|
| A setting goft does not have (`post_acton`) | Ignored | Refused |
| Capitals (`Name:`, `level: INFO`) | Read as lower case | Refused |
| A duration without a unit (`poll_interval: 5`) | 5 nanoseconds | Refused |
| A comma-separated string (`include: "*.csv,*.txt"`) | Split into a list | Refused; write a list |
| Quoted numbers and booleans (`workers: "4"`) | Converted | Refused; drop the quotes |
| Unquoted text (`password: 1234`) | Converted | Refused; add quotes |
| A setting with no value (`port:`) | Left out | Refused; remove the line |

**From v0.4.** `goft service install` and `goft service uninstall` are gone; the Windows service is [registered with `sc.exe`](service.md#windows). A service that is already registered goes on working.

**From v0.5.** Two mistakes that used to pass unnoticed are refused:

- a malformed pattern in `include` or `exclude`, which never matched anything;
- a run whose log file another goft process is writing, which damaged the records of both. A job that is run by hand or by cron while the service, or another run, writes to the same file needs [a `log.path` of its own](logging.md#files-and-rotation).

**From v0.5.3.** Settings that lose files or records are refused:

- a log file among the files that a job deletes or moves;
- a `move_to` in a directory where another enabled job has `delete_extraneous`;
- the same directory written in two cases, over `smb` or with `case_insensitive: true`, by jobs that [may not share it](#what-is-checked-at-startup);
- a log file that cannot be written. Files used to be transferred without a record. `goft jobs` and `goft test` do not look at this: the job, or the service, says so and exits with 2 when it starts.

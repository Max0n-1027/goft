# Troubleshooting

[日本語](troubleshooting-ja.md) · [Documentation](README.md)

Start with these two. The first checks the configuration, the credentials and access to both sides; the second shows which files a job would take.

```bash
goft -c goft.yaml test NAME
```

```bash
goft -c goft.yaml --run-once NAME --dry-run
```

If that does not settle it, run the job with `--log-level debug` and read the [log](logging.md).

## goft does not start

| Message | Cause and remedy |
|---|---|
| `... is not a setting (did you mean ...?)` | A misspelt or capitalised setting name. See [Writing values](configuration.md#writing-values). |
| `... must be a string, not a number: put the value in quotes` | YAML reads `1234` as a number. Write `"1234"`. |
| `environment variables are not set: ...` | The configuration names `${NAME}`, and the service does not have it. With systemd, set it in the unit. |
| `another goft process is running it (pid ...)` | The service, or another run, has the job. This goes for `--dry-run` too. Stop it first, or use `goft test`, which works alongside. |
| `log file ...: another goft process is writing to it (pid ...)` | The service, or another run, writes to the same log file. If it is not `goft` started twice, give the job [a `log.path` of its own](logging.md#files-and-rotation). |
| `log file ... cannot be written` | The account goft runs as may not write to the file or its directory. This also happens when another account wrote the file first: run the job [as the service's account](service.md#locks). |
| `lock ...: permission denied (accounts that share locks need ...)` | Another account made the lock file. See [Locks](service.md#locks). |
| `log file ... is among the files job ... deletes or moves` | The log is in a directory that the job clears, and its patterns select it. Move the log, or leave it out with `exclude`. |
| `include: ... is not a valid pattern` | A `[` without its `]`, or a `\` at the end. Write `\[` for a `[` in the name itself. |
| `schedule "..." cannot be used: ...` | The message says what is wrong. See [Writing a schedule](schedule.md#writing-a-schedule). |
| `yaml: ... found character that cannot start any token`, or `did not find expected alphabetic or numeric character` | A `schedule` or a pattern that starts with `@` or `*` needs quotes: `"*/15 * * * *"`. |
| `... is a job file from before goft ran several jobs at once` | See [Upgrading](configuration.md#upgrading). |

**The Windows service starts and stops again.** The reason is in the Application event log, as event 3 of the service. The System log only repeats status 2 as "The system cannot find the file specified", which has nothing to do with it. The usual reasons are a log without a `path` and a relative path in `binpath=`.

## A file is not transferred

`goft jobs NAME` shows the settings the job runs with, the defaults included.

| Check | |
|---|---|
| Does its name match `include`, upper and lower case included? | `*.csv` does not match `REPORT.CSV` |
| Does `exclude` match it, or a directory above it? | By default `*.tmp`, `*.part` and everything that starts with a dot |
| Is it in a subdirectory? | `recursive` is off by default |
| Is it still changing? | It is taken `stable_duration` after its last change. The debug record `scan complete` shows `found` and `settled`. |
| Does the job have a `schedule`? | It runs only at its times. `goft jobs` shows the next one, and the log says `scheduled run missed` when one was left out. |
| Is the name taken at the destination? | With `on_exists: skip` the log says `already_exists`, even if the contents differ |
| Is it too large? | The log says `size_limit` |
| Is it a symbolic link? | Only regular files are transferred |

`the source changed while it was being transferred` means that the program writing the file pauses for longer than `stable_duration`. Choose a longer one.

`... differ only in case` means that the destination cannot hold both files. Rename one.

`the server listed ..., which is not the name of a file in a directory` means that the server gave a name such as `../a.csv` in a listing. goft uses nothing from such a listing, since the name could lead out of the destination directory. The server is faulty, or not to be trusted.

`... cannot be named over ftp` means that the name contains a line break, which would end the FTP command. Rename the file, or use another protocol.

## A file is transferred again and again

- With `on_exists: overwrite` and `verify: none` that is how it works. Use `hash` or `length`.
- With `on_exists: update`, the destination does not keep modification times. `goft test` shows it as `send (times)`.
- `goft` and the destination may disagree about upper and lower case. See [`case_insensitive`](connections.md#upper-and-lower-case).

## SFTP

| Message | Cause and remedy |
|---|---|
| `knownhosts: key is unknown` | The server is not in `known_hosts`. Connect once with `ssh` under the account that runs goft. |
| `knownhosts: key mismatch` | The server presents another key than the one recorded. Find out why before you remove the old entry. |
| `no sftp authentication available` | There is neither a key nor a password. Under a service account, `~/.ssh` and ssh-agent are not yours. |
| `unable to authenticate` | The server accepted none of the keys, nor the password. `goft test` lists what was used. |
| `Too many authentication failures` | The agent holds more keys than the server accepts attempts. Set `private_key`. |
| `skipping the key ...: it is passphrase protected` | Add the key to ssh-agent, or set `private_key` and `private_key_passphrase`. |

**On Windows, an agent of Git Bash, MSYS or Cygwin cannot be used**, not by `ssh.exe` either. Clear `SSH_AUTH_SOCK`, or set `ssh_agent: \\.\pipe\openssh-ssh-agent`.

## FTP and FTPS

| Message | Cause and remedy |
|---|---|
| `no ftp credentials for ...` | Neither the configuration nor the netrc has both a user and a password. With `user` set, the netrc entry has to be for that `login`. |
| `certificate signed by unknown authority` | The certificate comes from a private CA. Set [`ca_file`](connections.md#ftps). |
| `certificate is valid for ..., not ...` | Write in `host` the name that is in the certificate. |
| `522 SSL connection failed: session reuse required` | The server resumes sessions only by ID. Turn on TLS 1.3 or session tickets on the server. |
| Signing in works, listing or sending hangs | The server's passive ports are blocked by a firewall. |

## A server on Windows

**Files are sent, then fail at verification or renaming, and `.goft.tmp` files stay behind.** The permissions of the directory apply to subdirectories but not to files. `sftp put` still works, since it neither reads back nor renames. Grant them with `(OI)` as well as `(CI)`, and delete the leftover files:

```
icacls C:\upload /grant "group:(OI)(CI)(M)" /T
del /s C:\upload\*.goft.tmp
```

**Two files that differ only in case overwrite each other**, or a file is sent although it is there. Set `case_insensitive: true`; goft cannot ask an sftp or ftp server.

## The connection breaks off

`the connection stalled: nothing moved for 5m0s` means the server stopped answering. The file is tried again. If the server is only slow, for example because it scans each file for viruses, raise `io_timeout`.

`no usable connection within connect_timeout 30s` means the server accepted the connection but did not finish signing in. Check the address and port, or raise `connect_timeout`.

## Leftover `.goft.tmp` files

They belong to transfers that were cut off when goft was killed, or whose temporary file the server did not let goft delete; the log then says `could not remove temporary file`. goft overwrites them when it sends the same file again, and never transfers them. While no job is running they can be deleted.

## The console shows garbled text

On Windows, run `chcp 65001` or use Windows Terminal. `--lang en` switches to English.

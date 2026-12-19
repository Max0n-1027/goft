# goft

[日本語](README-ja.md)

Watches directories and moves files over FTP, FTPS, SFTP or SMB — or between two
directories on the same machine — verifying every file it transfers. One
process runs every job in its configuration, as a service, until it is stopped.

```bash
goft -c goft.yaml                              # every enabled job, continuously
goft -c goft.yaml --run-once invoice-upload    # one job, once
goft -c goft.yaml jobs                         # list the jobs
goft -c goft.yaml test                         # check the configuration and each connection
goft schema > goft.schema.json                 # the JSON Schema of the configuration, for an editor
```

Add `--dry-run` to list what would be transferred without touching the
destination: for the jobs named by `--run-once`, or for every enabled job.

A job can also keep a copy in step, as `rsync --times --delete` does: send
only what is new or changed, and delete what the source no longer has. See
[Keeping a copy in step](docs/sync.md).

## What it does

For every file it finds on the sending side, goft:

1. waits until the file has stopped changing,
2. writes it to the receiving side under a temporary name,
3. verifies it, by default by reading it back and comparing xxHash digests,
4. renames it onto its final name only once verification passed,
5. applies the configured post-transfer action to the source.

A file only ever appears under its real name on the receiving side once it is
complete and verified. If the process is killed mid-transfer, all that is left
behind is a `.goft.tmp` file, which the next run overwrites. A retry writes
under a name of its own, `<name>.2.goft.tmp`, since the attempt it is replacing
may still be in progress at the other end; those are overwritten the same way
and never taken for files to transfer.

## Configuration

One file describes the service and its jobs; more jobs can come from files it
names with `job_files`. See [goft.example.yaml](goft.example.yaml) for the
annotated version, and [Running several jobs as a service](docs/service.md) for
how the pieces fit.

```yaml
service:
  log:
    path: /var/log/goft/goft.log
jobs:
  - name: invoice-upload
    direction: send             # local -> remote; recv is remote -> local
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: invoice-sftp        # a ~/.ssh/config Host alias works here
      path: /upload/invoice
    include: ["*.csv"]
    verify: hash
    on_exists: skip
    post_action: move
    move_to: /data/done/invoice
    log:
      path: /var/log/goft/invoice-upload.log
      level: info
      rotation: daily
```

`protocol: local` names a second directory on this machine instead of a server,
and the job is otherwise unchanged — same scan, same verification, same log:

```yaml
    remote:
      protocol: local
      path: /backup/invoice
```

The two directories must be separate; goft refuses a configuration where either
contains the other. See
[Copying between two local directories](docs/local-copy.md).

`protocol: ftps` is FTP with the login and every file encrypted by TLS. goft
asks for it with `AUTH TLS` on port 21, or with `implicit_tls: true` speaks TLS
from the first byte, on port 990. The server's certificate must name `host` and
be signed by a CA this machine trusts, or by one in the PEM file `ca_file`
names:

```yaml
    remote:
      protocol: ftps
      host: ftp.example.com
      path: /upload/invoice
      ca_file: /etc/goft/company-ca.pem   # for a certificate from a company's own CA
```

A server that cannot be verified, or will not speak TLS, is never logged in to.
See [Transferring over FTPS](docs/ftps.md).

Paths on this machine may be relative. They are resolved against the directory
of the file they are written in, once, when the configuration is read, and the
log records them in full.

Every job is checked at startup, on its own and against the others, and one
mistake stops goft starting at all. Between jobs goft refuses a name used twice,
two jobs taking from one directory when either deletes or moves what it sends,
and jobs passing files round in a loop. See
[Running several jobs as a service](docs/service.md#the-configuration).

Before any of that, each file is checked against the configuration's
[JSON Schema](docs/schema.md), which `goft schema` prints and an editor can
check the file against as it is written. A setting goft does not have — a
misspelt `post_acton`, or `Name` in capitals — a value of the wrong type, or a
choice that does not exist is reported on its line, every one in the file at
once, and stops goft starting. goft v0.3 ignored or converted some of these;
[Upgrading from v0.3](docs/schema.md#upgrading-from-v03) lists them.

### Credentials

Nothing needs to be written in plain text:

- `${VAR}` in any value is replaced from the environment. A variable that is not
  set is an error rather than an empty string, so a forgotten export stops the
  job at startup instead of surfacing later as a failed login. Only the
  `${...}` form is recognised: a `$` on its own is an ordinary character, so a
  password may contain one, and a variable named in a comment is ignored.
- **sftp** fills in anything you leave out from `~/.ssh/config`, including
  `HostName`, `Port`, `User`, `IdentityFile`, `UserKnownHostsFile` and
  `IdentityAgent`, and takes keys from ssh-agent as `ssh` does, so a key loaded
  with `ssh-add` needs no passphrase anywhere in the job. See
  [Authenticating with ssh-agent](docs/ssh-agent.md).
- **ftp** and **ftps** fill in `user` and `password` from `~/.netrc`, or
  `%USERPROFILE%\.netrc` on Windows. When the job sets `user`, only an entry
  with that `login`, or one with no `login` at all, gives the password, so a
  netrc may list several accounts on one server.
- **smb** has no file of its own; give it `user`, `password` and `share`.
- On **Windows**, a generic Credential Manager entry registered for goft fills
  in `user` and `password` for any protocol, including ftp. The entry is named
  `goft:<protocol>://<host>`, so one host can hold a separate credential per
  protocol:

  ```
  cmdkey /generic:goft:ftp://invoice-ftp /user:uploader /pass:secret
  cmdkey /generic:goft:smb://fileserver /user:svc-transfer /pass:secret
  ```

  It is read before `~/.netrc` and `~/.ssh/config`, so an ftp job with an entry
  registered needs no netrc at all, and an sftp job authenticating by password
  needs neither a password in the file nor a `User` in ssh_config. Only the user
  name and the password come from the store; `private_key_passphrase` unlocks a
  file rather than authenticating to a host, so it stays in the configuration or
  in `${VAR}`. `credential_target` reads an entry under some other name, and
  `use_credential_manager: false` skips the store.

  The credentials Windows keeps for network shares are a different kind, and
  the platform reserves them for its own authentication packages, so a share
  that Explorer or `net use` remembered cannot be reused here.

What the configuration file states always wins over a default file. Run
`goft test` to see the values that were resolved and where each one came from.

`Match host` and `Match all` in ssh_config are understood. Any other `Match`
criterion makes the parser reject the whole file, and a default file it rejects
is skipped with a warning — none of its settings apply, while the other default
file still does; a file named by `ssh_config_file` is an error instead.
`ProxyJump` and `ProxyCommand` are not supported, and are reported as warnings
rather than applied silently. Put the settings you need directly in the job
instead.

ssh-agent is found as `ssh` finds it: `ssh_agent` in the job, then
`IdentityAgent` in ssh_config, then `SSH_AUTH_SOCK`, then on Windows the pipe of
the OpenSSH Authentication Agent service. Keys are offered in the order OpenSSH
offers them — the agent's copy of each key file it holds, the agent's other
keys, then key files it does not hold — and a password only after all of them.
`use_ssh_agent: false` leaves the agent out. An agent the job, ssh_config or
`SSH_AUTH_SOCK` points at but that cannot be reached is reported as a warning,
and the job carries on without it.

Keys goft finds for itself — `IdentityFile` in ssh_config, or
`~/.ssh/id_ed25519` and `~/.ssh/id_rsa` — are offered only when they can be
used as they stand, or the agent holds them. One that is passphrase protected
while no `private_key_passphrase` is set and the agent does not hold it is
skipped with a warning, so the passphrase on a person's own key does not stand
in the way of a job that authenticates by password. A key named by
`private_key` is always offered, and it is the only key offered: the agent's
other keys are left out, as `IdentitiesOnly yes` in ssh_config also leaves them
out. If the agent holds it, no passphrase is needed; if not, failing to unlock
it is an error.

`StrictHostKeyChecking` in ssh_config is honoured, with a warning either way.
`no` turns host key verification off. `accept-new` behaves as it does for
OpenSSH: the key of a host that known_hosts does not list yet is accepted and
recorded there — creating the file if need be — while a host that is listed
with a different key is refused, since that is what a man in the middle looks
like.

For a host known_hosts lists, goft negotiates only the kinds of host key it
holds for that host, as OpenSSH does. A known_hosts with just the host's
ed25519 key — what `ssh` often leaves behind — is therefore enough, even though
the server also has keys of other kinds.

### Running as a service

`goft` with no command runs every enabled job side by side until it is stopped,
each one watching its own directory. Every job holds a lock while it runs, so a
`--run-once` of a job the service is running is refused rather than run twice.
On Linux one systemd unit runs everything:

```ini
# /etc/systemd/system/goft.service
[Service]
ExecStart=/usr/local/bin/goft -c /etc/goft/goft.yaml
Restart=always
RestartSec=60
```

On Windows goft is a native service, registered like any other with `sc.exe`
from an administrator's prompt; every log has to go to a file there, since a
service has no console:

```
sc.exe create goft binpath= "C:\goft\goft.exe -c C:\ProgramData\goft\goft.yaml" start= auto
sc.exe start goft
```

The service writes its own log — which configuration, which jobs, when it
stopped — and each job writes to its log as before. Every record carries `job`
and `direction`, so several jobs can share one file and still be told apart.
[Running several jobs as a service](docs/service.md) covers the configuration,
the locks, both platforms, and moving from one job per file.

## Behaviour worth knowing

**Detection is not instant.** A watching job runs one cycle at a time and
sleeps `poll_interval` between them, and a file is picked up by the first scan that
has seen it unchanged for `stable_duration`. Once a file stops changing it
therefore waits for the next scan, and then for `stable_duration` rounded up to
whole poll intervals — between 5 and 10 seconds with the defaults. Running
cycles serially is what makes it impossible for a file to be picked up twice
while it is still being sent.

**A file is only transferred once it stops changing.** goft compares size and
modification time across cycles rather than trusting the timestamp alone,
because tools that preserve timestamps (`cp -p`, `rsync --times`) leave the
modification time at the source file's old value while the copy is still
running.

**A file that changes during its transfer is neither published nor removed.**
Settling can be fooled by a writer that pauses for longer than
`stable_duration` and then carries on. So the bytes read are also checked
against the size the file settled at, and nothing is published under the real
name if they differ. When `post_action` would delete or move the source, the
source is looked at once more just before, and one that has changed since it
was sent is left where it is. Either way the file is recorded as failed, is not
retried at once, and the next cycle's settling decides when to try again.

**FTP timestamps are coarse.** FTP has no stat command; the modification time
comes from `MLST` where the server supports it and from a directory listing
otherwise, which can be accurate only to the minute. Allow for that in
`stable_duration` when downloading from an FTP server. `on_exists: update`
needs the second, so on a server without `MLST` it asks `MDTM` instead, one
request per file.

**`on_exists: skip` leaves the source in place.** Skipping means no transfer
happened, so `post_action` does not run either, and the file will be examined
again on every cycle. Use `post_action` (or `on_exists: overwrite`) if the
sending directory should not keep growing.

**Empty directories are only removed if you ask.** With `remove_empty_dirs`, a
subdirectory this cycle took the last file out of is removed, and its parent too
if that leaves it empty. The sending root is never removed, and neither is a
directory goft did not empty — one that was already empty, or that something
wrote to in the meantime, is left alone. It needs `post_action: delete` or
`move`, since with `none` the source files stay where they are. See
[The life of one file](docs/transfer-lifecycle.md).

**Who sets the mode of a transferred file depends on the destination.** Writing
into a directory on this machine — `protocol: local` included — or onto an SMB
share, goft creates the file 0644, subject to the process umask, so that
whatever consumes it next can read it. Over sftp and ftp it sends no mode at
all and the server decides: OpenSSH's sftp-server uses 0666 for a file the
client gave no mode for. Windows has no modes to act on either way: a file
written there, locally or by a Windows SFTP server, takes the permissions of
the directory it lands in. Verified against OpenSSH 9.5p2 for Windows on
Windows 11 — a file transferred into a directory carrying an inheritable grant
came out with that grant, marked inherited, exactly like a subdirectory goft
created alongside it.

**A Windows destination has to grant its permissions to files, not only to
folders.** An access rule carrying `(CI)` alone is inherited by subdirectories
and not by the files in them, and `icacls upload /grant "group:(CI)(M)"` is an
easy way to arrive at one. The directories goft creates then come out right
while the files it writes inherit nothing, which is the shape of the problem
seen from the outside. The transfer gets as far as putting the bytes there and
fails after: creating the file is checked against the directory, and everything
that follows against the file. With `verify: hash` it fails reading the file
back; with `verify: length` or `none` it reaches the rename, which needs delete
permission on the temporary file, and fails there. A plain `sftp put` neither
reads back nor renames, so a directory set up this way looks fine until goft is
pointed at it.

Removing the temporary file is refused as well — logged as `could not remove
temporary file` — so a `.goft.tmp` stays behind, and from the next cycle the
write fails too, because the account cannot reopen the file it created itself.
Grant `(OI)` alongside `(CI)`, push it down over what is already there, and
clear what was left:

```
icacls C:\upload /grant "group:(OI)(CI)(M)" /T
del /s C:\upload\*.goft.tmp
```

Verified the same way: same server, same non-administrator account, same job.
With `(OI)(CI)` both files transfer; with `(CI)` alone both fail, at the
verification or at the rename according to `verify`; and running those two
commands over the failed state turns it back into a working one.

**Windows refuses a name it would store as something else.** A file the server
calls `2026:01.csv` cannot be written to a Windows disk under that name: the
colon opens an NTFS alternate data stream, so the bytes end up hidden inside an
empty file called `2026`, invisible to Explorer, to `dir`, to a backup and to
goft's own next cycle. Reading the file back finds it again — the same
reinterpretation happens on the way in — so verification passes and the transfer
looks like a success. A trailing dot or space is the same story: Windows drops
it, and the file arrives under a name that is not the one the server used. So
are the reserved device names (`con`, `nul`, `aux`, `com1` and the rest), which
ordinary Win32 path resolution cannot reach afterwards. Because none of this can
be caught after the fact, writing onto a Windows disk — a `recv` job, or a
`send` job with `protocol: local` — refuses such a name before writing
anything, records the file as failed and says what about the name was the
problem. It is not retried, since the name would be refused identically next
time. The rest of the cycle carries on, and every name Windows can hold as
written is transferred as before.

**Names that differ only in case are not merged.** A Windows or macOS disk or
an SMB share cannot hold `A.csv` and `a.csv` side by side, while a Linux source
can. When one cycle finds both, neither is sent and both are recorded as
failed: sending them would keep only one, report both as delivered, and with
`post_action: delete` remove both sources. goft knows this of a directory on a
Windows or macOS machine and of an SMB share. An sftp or ftp server is taken to
tell case apart, since neither protocol has a way to ask, so for one that does
not — OpenSSH on Windows, say — set `remote.case_insensitive: true`. The same
setting set to `false` tells goft the opposite, for a share or a disk that has
been made case sensitive.

**A connection that goes quiet is given up on.** Opening one — for sftp asking
ssh-agent for its keys, then the TCP connection, the handshake, the login and,
for SMB, mounting the share — has to finish within `remote.connect_timeout` (30
seconds by default). Once open, a connection that moves no data for
`remote.io_timeout` (5 minutes) while something is waiting on it is dropped, and
the file is tried again over a new one. That measures silence, not duration: a
large file that keeps moving is never cut off, and nor is a connection that is
merely idle between files. Without these, a server that accepted the connection
and then hung held a watching job there for good, since cycles run one at a
time.

**A bandwidth limit holds for the whole job.** `remote.bandwidth_limit_mibs`
caps the file data a job moves to and from its remote side, in MiB/s — the unit
of `rate_mibs` in the log, and `0.5` works — for its workers together, not for
each. It counts what is sent and received and what is read back from that side
to verify or compare a file, so with `verify: hash` a file sent crosses the link
twice. Listings and the like are not counted. With `protocol: local` it limits
the other directory, a network share mounted there, say. 0, the default, is no
limit; anything else must be at least 0.001, about 1 KiB/s.

**Stopping finishes what is under way.** Ctrl+C or SIGTERM — or the Windows
service manager — stops every job from starting anything new, while a file already being transferred is finished — a
stop never leaves more than a `.goft.tmp` behind, and usually not even that.
One that has stalled is dropped after `remote.io_timeout`, which bounds how
long a stop can take; one under a `remote.bandwidth_limit_mibs` still finishes
within the limit, so a large file on a slow one makes a stop take a while. The
cycle's summary is still written, as `cycle interrupted` with the number of
files not started; the service then exits 0, and `--run-once` exits 2, since
the run did not finish.

**A watching job that keeps failing goes quiet rather than loud.** When a whole
cycle cannot run — an unreachable server, say — the pause before the next one
doubles, up to five minutes, and returns to `poll_interval` as soon as a cycle
succeeds. A job polling every second against a server that has gone for good
would otherwise write tens of thousands of identical errors a day.

**A failed file is retried, but only when that could help.** Within a cycle a
file is attempted up to `retry.max_attempts` times (3 by default). A dropped
connection or a failed verification is retried; a missing file, a permission
error or a 5xx reply from the server is not, because the next attempt would
fail the same way. The connection is rebuilt before each retry, since retrying
over one that has just died would fail identically. `retry.max_attempts: 1`
turns it off.

Post-processing is the exception: if the file arrived but `post_action` failed,
only the post-processing is tried again. Re-sending a file that is already
there would achieve nothing. The same rules decide whether that is worth
another go, so a name already taken under `move_to` is reported at once rather
than retried.

**`on_exists: overwrite` avoids pointless transfers.** Before overwriting,
goft compares the existing file using the configured `verify` method and skips
the transfer when the two already match. With `verify: none` there is nothing
to compare, so the file is always sent again.

**`on_exists: update` decides by size and time, and reads nothing.** A file is
sent when the destination has none of that name, or one whose size or
modification time, to the second, differs from the source's; the copy is then
given the source's time, so the next cycle finds it unchanged. A file changed
at the destination with its size and time kept is not noticed, which
`overwrite` would notice at the cost of reading both sides. The destination
has to keep the times goft sets: `goft test` checks it for a `send` job, and an FTP server with
neither `MFMT` nor `MDTM` given a time cannot. It needs `post_action: none`.

**`delete_extraneous` deletes only what the job would have sent.** The
destination is walked with the job's own `include`, `exclude` and `recursive`,
so a name the job does not select is never deleted, nor is anything under a
directory it prunes, nor goft's own temporary files, nor the copy of a source
file still settling or over `max_file_size_mb`. A directory is deleted only
once nothing is left in it. Deleting comes after the transfers. `max_delete`
stops a cycle from deleting anything at all when it would delete more files
than that — a source that only looks empty, an unmounted disk say, would
otherwise empty the destination — and goft warns at startup when it is not
set. It needs `post_action: none`, and no other job may write where such a job
does. See [Keeping a copy in step](docs/sync.md).

## Status

SFTP, FTP and SMB have been exercised against real servers: OpenSSH 10.2,
vsftpd 3.0.5 and Samba 4.23, transferring in both directions and comparing
checksums outside of goft. FTPS has been exercised the same way against vsftpd
3.0.5, with explicit and with implicit TLS, and with session reuse required as
vsftpd requires it by default.

`go test ./...` needs nothing external: it runs an SSH server and an FTP server,
which speaks FTPS as well, in process. SMB has no such server available, so its transfer methods are only
covered by the live suite below. Two FTP behaviours are the same story — a
missing path answered with an empty listing, and a directory that DELE will not
remove — because the in-process server does neither, while vsftpd does both.

To point the live suite at a server of your own:

```bash
GOFT_LIVE_PROTOCOL=sftp GOFT_LIVE_HOST=192.168.0.10 \
GOFT_LIVE_USER=user GOFT_LIVE_PASSWORD=secret \
GOFT_LIVE_PATH=/home/user/goft-test \
GOFT_LIVE_KNOWN_HOSTS=/path/to/known_hosts \
go test -count=1 ./internal/fsys/ -run Live -v
```

The same variables work for `ftp`, `ftps` and `smb`. Add `GOFT_LIVE_CA_FILE`
and, for implicit TLS, `GOFT_LIVE_IMPLICIT_TLS=true` for `ftps`, and
`GOFT_LIVE_SHARE` for `smb`. Pass `-count=1`: Go caches test results and cannot tell that the server
changed underneath it.

### Windows

`go test ./...` passes on Windows as it does elsewhere. Behaviour that only
exists there — locked files, the names Windows will not store, `%USERPROFILE%`,
paths past `MAX_PATH`, the display language — is covered by the
`_windows_test.go` files, which are built only on Windows. Going the other way,
a test whose expectations are those of a POSIX file system calls `requirePOSIX`
and says why, so it reports as skipped rather than failing on Windows; each of
those has a Windows counterpart asserting what the same code does there instead.

The ssh-agent tests there serve the agent protocol on a named pipe of their
own, the way the OpenSSH Authentication Agent service does, so they need no
agent to be running. Those cover how the pipe is opened as well as what comes
over it: that a pipe with no free instance is waited for and still gives up at
the deadline, and that the server on the far end is handed a token it can
identify the job's account with but not act as — which a pipe server can
otherwise do, and the agent's pipe name is there for the taking on a machine
where the service is not running.

The Windows service is tested without the service manager: the tests drive
goft's handler the way the manager does — start, interrogate, stop — and check
the states it reports, and the exit code of a start that fails. Registering a
service with `sc.exe` and starting it under the manager needs an administrator,
so that is left to a manual check.

Two tests are opt-in, because they change the machine they run on. One writes
to the credential store of whoever runs it: it registers an entry under a host
no job would use and removes it again. The other registers an event log source,
as the service does when it first starts, which needs an administrator, and
removes it again:

```bash
GOFT_WINCRED_TEST=1 go test -count=1 ./internal/fsys/ -run Credential -v
GOFT_EVENTLOG_TEST=1 go test -count=1 ./cmd/ -run EventSource -v
```

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Finished normally, including the service stopping on a signal |
| 1 | The run completed but at least one file failed, or a deletion failed or was held back by `max_delete` |
| 2 | The run could not be completed: bad configuration, the connection failed, the job was locked by another goft, or it was stopped before it finished |

With several `--run-once`, the worst of them decides. `goft test` exits 2 when a
job cannot be used as configured: it checks each job in the direction it runs,
so a read-only account is fine for a `recv` job and fails a `send` job.

## Output

The JSON Lines log is the record; the human readable output on stdout is for
whoever is watching. `--run-once` prints it by default, the service does not,
and `--console` / `--no-console` override either way.

The service reports a cycle once it is over, each job's report in one piece,
and stays silent about cycles where nothing moved, so a working watcher with nothing to do prints nothing at all.
A cycle that could not run — an unreachable server, say — is always reported.

### Language

What goft says to a person — the console, `goft test`, `--help` and error
messages — is in English or Japanese. `--lang en|ja` chooses, then the
`GOFT_LANG` environment variable, then the locale (`LANGUAGE`, `LC_ALL`,
`LC_MESSAGES`, `LANG`), then on Windows the account's display language;
anything else is English. A value other than `en` or `ja` in `--lang` or
`GOFT_LANG` is an error.

```bash
goft --lang ja test                     # 日本語で
LANG=C goft --run-once invoice-upload   # in English, whatever the session uses
```

The log is in English whatever the language, so that the same event is always
written the same way and a search or an alert does not depend on who started
the job. Setting names, and what the operating system or a library reports,
appear as they are in either language. See
[What a run looks like on screen](docs/console-output.md#language).

Both outputs are UTF-8, the log because JSON is defined that way and the console
because a file name is printed as it is stored. A Windows console left on its
regional code page will therefore garble anything outside ASCII; `chcp 65001`,
Windows Terminal or PowerShell 7 shows it properly. The bytes written are the
same either way, so a redirected log is unaffected.

When no log file is configured and the console output is on, the JSON log goes
to stderr so the two never mix:

```bash
goft --run-once invoice-upload 2>/dev/null    # just the readable output
goft --run-once invoice-upload >/dev/null     # just the JSON log
```

With `verify: hash`, the default, every transfer records `hash_src` and
`hash_dst` at info level, so the log is enough on its own to show that a file
arrived intact. A file skipped because the destination already held the same
content records them too: not sending needs its evidence as much as sending
does. Both ends are recorded in full — `/data/out/invoice/a.csv` and
`sftp://host/upload/invoice/a.csv` — because a path relative to a root the
reader cannot see identifies nothing.

Each run opens with the settings it is about to use, defaults included, so a
log kept for auditing answers "what moved this file, and how" on its own:

```json
{"msg":"starting","job":"invoice-upload","direction":"send","event":"lifecycle",
 "config":{"file":"/etc/goft/goft.yaml","name":"invoice-upload",
 "local":{"path":"/data/out/invoice"},
 "remote":{"protocol":"sftp","host":"invoice-sftp","path":"/upload/invoice",
           "user":"uploader","password":"REDACTED"},
 "verify":"hash","on_exists":"skip","post_action":"move", ...}}
```

Passwords and passphrases are reported as set, never as their value.

The level decides which records are written; `log.fields` decides what each
transfer record carries:

```yaml
log:
  fields: [src, dst, bytes, result, error, hash_src, hash_dst]
```

Omit the key for every field but `rate_mibs`, which joins them at debug level.
`time`, `level`, `msg`, `job`, `direction`, `event` and `cycle_id` are always
written, since a record missing those cannot be placed.

`cycle_id` is a fresh ULID for each pass over the sending side, shared by every
record that pass produced — the transfers, their retries and the summary — so
one cycle can be picked out of a log a watcher has been appending to for days:

```bash
jq -r 'select(.cycle_id == "01M61Q5MEW1GXNTGGTPZ35QTZK")' goft.log
```

A ULID begins with the time the pass started, to the millisecond, so sorting by
`cycle_id` puts the passes in the order they started.

Startup and shutdown records carry no `cycle_id`, because they belong to the
process rather than to any one pass. The field names are listed in
[goft.example.yaml](goft.example.yaml), and an unknown one is a configuration
error rather than something silently ignored.

`log.level` is the only verbosity setting, and it governs both outputs. See the
table at the end of [goft.example.yaml](goft.example.yaml).

[docs/log-example.md](docs/log-example.md) walks through a real log line by
line: a transfer and its hashes, a skip, a retry and its backoff, a failure, and
what the same run looks like at debug level.

## Documentation

The pages under [docs/](docs/README.md) walk through the behaviour with output
from real runs:

- [Running several jobs as a service](docs/service.md) — the configuration, `--run-once`, locks, systemd and the Windows service, moving from one job per file
- [Checking the configuration with JSON Schema](docs/schema.md) — the schema in an editor, what goft checks, upgrading from v0.3
- [What gets transferred](docs/file-selection.md) — names, settling, the size cap
- [Copying between two local directories](docs/local-copy.md) — `protocol: local`
- [Authenticating with ssh-agent](docs/ssh-agent.md) — where the agent is found, which keys are offered, running as a service
- [Transferring over FTPS](docs/ftps.md) — explicit and implicit TLS, certificate verification and `ca_file`, servers that require session reuse
- [Keeping a copy in step](docs/sync.md) — `on_exists: update`, `delete_extraneous` and `max_delete`
- [The life of one file](docs/transfer-lifecycle.md) — temporary name, verification, rename, post-transfer actions, retries
- [A log, line by line](docs/log-example.md) — a real log explained record by record
- [What a run looks like on screen](docs/console-output.md) — `goft test`, `--dry-run`, a transfer, the language it is shown in

`go doc` covers the command and every package:

```bash
go doc .                    # usage, configuration, flags, exit status
go doc ./internal/engine    # how a transfer cycle works
go doc ./internal/fsys      # what a protocol implementation has to provide
```

## Building

```bash
./build.sh
```

Every dependency is pure Go, so no cross toolchain is involved. Binaries land
under `build/<os>/<arch>/`:

```
build/linux/amd64/goft
build/windows/amd64/goft.exe
build/darwin/arm64/goft
```

Pass platforms to narrow it down, and `VERSION` to stamp a release:

```bash
VERSION=v1.0.0 ./build.sh linux/amd64 windows/amd64
```

`goft version` reports what was stamped. Setting `SOURCE_DATE_EPOCH` makes the
build reproducible. For a plain local build, `go build .` still works; its
`goft version` reports the version and commit Go recorded from git, and no
build date.

### Releases

Binaries are published on the [releases page](https://github.com/Max0n-1027/goft/releases):
a versioned release for each `v*` tag, and a prerelease named
`main-<date>-<commit>` for every push to `main`. The latter are builds rather
than releases — unsupported, superseded by the next commit — and only the five
most recent are kept.

Each archive holds the binary, both READMEs and the pages under `docs/` they
link to, the licence, the example configuration and the JSON Schema
(`schema/goft.schema.json`), and `SHA256SUMS` covers them all:

```bash
version=v0.2.2    # the release you downloaded
tar xzf goft_${version}_linux_amd64.tar.gz
sudo install goft_${version}_linux_amd64/goft /usr/local/bin/
sha256sum -c SHA256SUMS --ignore-missing
```

[The workflow](https://github.com/Max0n-1027/goft/blob/main/.github/workflows/release.yml) runs `gofmt`, `go vet` and
`go test -race` first, so a build that fails them is never published. It
publishes what `./package.sh` produces, which is the same command to run by
hand:

```bash
VERSION=v1.0.0 ./package.sh
```

### Installing with go install

With Go 1.25 or later, goft can be built from source and installed in one step:

```bash
go install github.com/Max0n-1027/goft@latest
```

The binary goes to `$(go env GOPATH)/bin`, or to `GOBIN` if it is set. Only the
binary is installed: `goft schema` prints the JSON Schema, and the example
configuration and the documentation are in the repository and in every release
archive. `goft version` reports the release that was fetched and no commit or
build date, which `go install` does not record. Releases up to v0.4.1 cannot be
installed this way, since their module was named `goft` rather than
`github.com/Max0n-1027/goft`.

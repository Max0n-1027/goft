# Running as a service

[日本語](service-ja.md) · [Documentation](README.md)

`goft` without `--run-once` runs every enabled job side by side and keeps going until it is stopped. One process and one configuration are enough for all the jobs of a machine.

## How the service behaves

**Starting is all or nothing.** If any enabled job cannot start, because another process is running it or its `ssh_config_file` cannot be read, none does, and goft exits with status 2. A server that cannot be reached is not such a case: the job starts and keeps trying.

**Each job runs its own cycles.** A cycle looks for files, transfers them and ends; the next one begins `poll_interval` later, or [at a set time](schedule.md) if the job has a `schedule`. Cycles of one job never overlap, and a slow server holds up only its own job.

**A cycle that fails is tried again, more and more slowly.** When a whole cycle fails, for instance because the server is down, the pause doubles each time, up to 5 minutes, or `poll_interval` if that is longer. The first cycle that works brings it back to `poll_interval`. A job with a `schedule` [tries for an hour](schedule.md#how-a-scheduled-job-behaves).

**Stopping finishes what has begun.** On Ctrl+C, SIGTERM or a stop from the Windows service manager, jobs start no new file, finish those under way and exit with status 0. A stalled connection is dropped after `io_timeout`, 5 minutes by default, so a stop can take that long, and longer for a large file under a `bandwidth_limit_mibs`. If the process is killed instead, a `.goft.tmp` file may stay at the destination; the file is sent again after the next start.

**The service has a log of its own**, set by `service.log`. It records starting, stopping and a start that failed; what a job does goes to the job's log.

```jsonl
{"time":"2026-12-22T06:02:41.837193221+09:00","level":"INFO","msg":"service starting","event":"service","config":"/etc/goft/goft.yaml","job_files":["/etc/goft/jobs.d/archive.yaml"],"jobs":["invoice-upload"],"lock_dir":"/var/lib/goft/locks"}
{"time":"2026-12-22T06:02:51.886012185+09:00","level":"INFO","msg":"service stopping","event":"service"}
{"time":"2026-12-22T06:02:51.886036124+09:00","level":"INFO","msg":"service stopped","event":"service"}
```

## Locks

A job holds a lock while it runs, so that two processes never run it at the same time. The second one is refused with exit status 2:

```console
$ goft --run-once invoice-upload
goft: job "invoice-upload": another goft process is running it (pid 4242)
```

A log file is locked too, for as long as a process may write to it, since two processes writing one file damage each other's records. This covers `service.log` as well as the logs of the jobs, so a second `goft` with the same configuration is refused:

```console
$ goft
goft: log file /var/log/goft/goft.log: another goft process is writing to it (pid 4242)
```

A run that is refused writes nothing to the log in question. A job that has to run beside the service, although it is not one of the service's, needs a `log.path` that no job of the service uses.

The operating system releases a lock when the process ends, however it ends. Lock files left in the directory are harmless.

Locks are kept in `service.lock_dir`, by default:

- on Windows, `%ProgramData%\goft\locks`, shared by all accounts;
- elsewhere, `/tmp/goft-<uid>`, private to the account goft runs as. goft refuses to use it if it belongs to someone else or is open to others.

Two processes see each other only if they use the same directory. Set `lock_dir` when that would not be so: when the service and a person use different accounts, or with systemd's `PrivateTmp`.

The simplest way to run a job of the service by hand is as the service's own account, which has the same locks, keys and logs:

```bash
sudo -u svc-transfer goft -c /etc/goft/goft.yaml --run-once invoice-upload
```

For different accounts to share locks on Linux or macOS, give the directory a group they are all in, and let the group write to it. goft then opens each lock file to that group. Do not set the sticky bit.

```bash
sudo install -d -o svc-transfer -g goft -m 2770 /var/lib/goft/locks
```

Only locks are shared this way. A log file belongs to the account that first wrote it, and a job whose log cannot be written does not run, so accounts that share locks need log files of their own.

A job is identified by its name and the file that defines it. Jobs of the same name in two different files are different jobs.

## Linux: systemd

```ini
# /etc/systemd/system/goft.service
[Unit]
Description=goft file transfer
Wants=network-online.target
After=network-online.target

[Service]
ExecStart=/usr/local/bin/goft -c /etc/goft/goft.yaml
User=svc-transfer
Restart=always
RestartSec=60
# Longer than io_timeout, so that a stop can finish.
TimeoutStopSec=330

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl enable --now goft
```

```bash
sudo systemctl restart goft
```

Without `service.log.path`, the service log goes to the journal: `journalctl -u goft`.

The service does not see the environment of a login session. Give it the variables the configuration names with `Environment=` or `EnvironmentFile=`, and see [ssh-agent](sftp.md#ssh-agent) if a job signs in through an agent.

## Windows

goft runs as a native Windows service. Register it with `sc.exe`, from a Command Prompt run as administrator:

```
sc.exe create goft binpath= "C:\goft\goft.exe -c C:\ProgramData\goft\goft.yaml" start= auto
sc.exe failure goft reset= 86400 actions= restart/60000/restart/60000/restart/60000
sc.exe failureflag goft 1
sc.exe start goft
```

- `sc.exe` needs the space after each `=`.
- Write both paths in full; a service starts in `C:\Windows\System32`.
- `failure` restarts the service a minute after it fails. `failureflag 1` makes that include a start goft itself gave up on, such as a mistake in the configuration.
- Quote a path that contains spaces, with backslashes before the quotes: `binpath= "\"C:\Program Files\goft\goft.exe\" -c C:\ProgramData\goft\goft.yaml"`.

In PowerShell, type `sc.exe` in full, since `sc` is something else there, or use `New-Service`:

```powershell
New-Service goft -BinaryPathName '"C:\Program Files\goft\goft.exe" -c C:\ProgramData\goft\goft.yaml' -StartupType Automatic
```

**Every log needs a file.** A service has no console, so `service.log.path` and the `log.path` of every enabled job are required.

**The event log says why a start failed.** goft writes to the Application log, with the service's name as the source:

| Event | Meaning |
|---|---|
| 1 | Every job has started |
| 2 | The service stopped |
| 3 | The service could not start, with the reason |

goft registers the event source when the service first starts, which takes an administrator's rights. LocalSystem has them. Under an account without them the events are still written, but Event Viewer adds a note that it cannot find their description.

**LocalSystem has a home directory of its own**, `C:\Windows\System32\config\systemprofile`. It does not see your `~\.ssh`, `.netrc` or Credential Manager entries. Name key and `known_hosts` files by full path, or run the service as another account:

```
sc.exe config goft obj= .\svc-transfer password= <password>
```

**To replace `goft.exe`**, stop the service first. **To remove the service:**

```
sc.exe stop goft
sc.exe delete goft
```

The event source stays, so that old events remain readable. `reg delete HKLM\SYSTEM\CurrentControlSet\Services\EventLog\Application\goft /f` removes it.

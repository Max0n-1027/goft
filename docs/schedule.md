# Running at set times

[日本語](schedule-ja.md) · [Documentation](README.md)

A job of the service normally looks for files every `poll_interval`. With `schedule` it runs at set times instead, given as a cron expression:

```yaml
jobs:
  - name: report-upload
    direction: send
    local:
      path: /data/out/report
    remote:
      protocol: sftp
      host: report-sftp
      path: /upload/report
    schedule: "0 2 * * 1-5"       # at 2:00, Monday to Friday
```

A job has either `schedule` or `poll_interval`, not both. The jobs of one service may differ in this. `goft jobs` shows when each scheduled job runs next.

A job can also be started by [the scheduler of the operating system](#with-the-scheduler-of-the-system), without the service.

## Writing a schedule

The five fields are those of a crontab, in the same order:

| Field | Values |
|---|---|
| Minute | `0`-`59` |
| Hour | `0`-`23` |
| Day of the month | `1`-`31` |
| Month | `1`-`12`, or `JAN`-`DEC` |
| Day of the week | `0`-`6`, or `SUN`-`SAT`. Sunday is 0. |

`*` stands for every value, `1-5` for a range, `1,15` for a list and `*/15` for every fifteenth value.

| `schedule` | When the job runs |
|---|---|
| `"30 6 * * *"` | Every day at 6:30 |
| `"*/15 9-17 * * MON-FRI"` | Every 15 minutes from 9:00 to 17:45, Monday to Friday |
| `"0 0 1 * *"` | On the first of each month at 0:00 |
| `"@daily"` | Every day at 0:00. There are also `@hourly`, `@weekly` (Sunday), `@monthly` and `@yearly`. |

- **Always use quotes.** To YAML, a `*` or `@` at the start means something else.
- **If both the day of the month and the day of the week are given, either is enough**, as in cron: `"0 0 13 * 5"` runs on every 13th and on every Friday.
- **Not everything that some crontabs allow is accepted**: `7` for Sunday, a sixth field for seconds, `L`, `@reboot`, `@every` and `TZ=` are refused at startup. So is a date that does not exist, such as February 30.

## How a scheduled job behaves

**It does not run when the service starts**, but waits for its time. A wrong password would show only then, so try the job with `goft test`, or run it once with `--run-once`, which runs it at once whatever its schedule.

**It waits for files to be finished within the run.** Like `--run-once`, it looks at them twice, `stable_duration` apart. A file that is still changing is left for the next run.

**A run that fails as a whole is tried again for up to an hour.** When the server cannot be reached, for instance, goft tries again after 10 seconds and then at growing intervals of up to 5 minutes. It gives up an hour after the time the run was due, or when the next run is due if that is sooner.

**A single file that fails** is tried again as [`retry`](transfer.md#failures-and-retries) says, and after that not before the next run.

**A run that was missed is not made up for.** That is one whose time passed while goft was not running, or while the run before was still under way. If the machine was asleep, the run takes place when it wakes, but only within an hour of its time. goft records what it left out as `scheduled run missed`, except for the time it was not running.

**The times are those of the machine's clock**, in its time zone. Where clocks change for summer time, a time that is skipped is not run on that day, and one that comes twice is run twice. Restart goft after changing the time zone of the machine.

## In the log

Each run is recorded, also when there was nothing to do, and so is the time of the next one. This job runs every minute:

```jsonl
{"time":"2026-12-23T20:10:00.027480847+09:00","level":"INFO","msg":"nothing to transfer","job":"report-upload","direction":"send","cycle_id":"01MAH9FZTVMB8KXEY1E7QGYW9S","event":"scan"}
{"time":"2026-12-23T20:10:00.027558188+09:00","level":"INFO","msg":"waiting for the next run","job":"report-upload","direction":"send","event":"lifecycle","next_run":"2026-12-23T20:11:00+09:00"}
```

While the server cannot be reached, `retry_in_ms` says when the run is tried again. It is missing from the last record, when goft has given up:

```jsonl
{"time":"2026-12-23T20:10:03.046089451+09:00","level":"ERROR","msg":"transfer cycle failed","job":"report-upload","direction":"send","cycle_id":"01MAH9FZTVMB8KXEY1EB9YK9EB","event":"summary","error":"dial report-sftp:22: dial tcp 10.0.4.12:22: connect: connection refused","consecutive_failures":1,"retry_in_ms":10000}
{"time":"2026-12-23T20:10:13.054257219+09:00","level":"ERROR","msg":"transfer cycle failed","job":"report-upload","direction":"send","cycle_id":"01MAH9GCHPFAQ4FYVMWW5E3EWZ","event":"summary","error":"dial report-sftp:22: dial tcp 10.0.4.12:22: connect: connection refused","consecutive_failures":2,"retry_in_ms":20000}
```

## With the scheduler of the system

cron, a systemd timer or the Windows Task Scheduler can run `goft --run-once NAME` instead. No service is needed then, and a systemd timer or the Task Scheduler can also make up for a run that was missed while the machine was off. In return, goft does not try again when the server cannot be reached: it exits with status 2.

This applies to all three:

- **Set `log.path` in the job and add `--no-console`.** goft then prints nothing unless something goes wrong. Without `log.path` the log itself goes to the standard output.
- **The [exit status](commands.md#exit-status) says how it went**: 0 when everything went through, 1 when a file failed, 2 when the run could not start or finish.
- **Runs do not overlap.** One that starts while the one before is still busy is refused with exit status 2.
- **If the service uses the same configuration**, give the job `enabled: false`, so that the service leaves it alone, and [a `log.path` of its own](logging.md#files-and-rotation).
- **The environment is not that of a login session.** Provide the variables the configuration names as `${NAME}`.

### cron

```
0 2 * * 1-5 /usr/local/bin/goft -c /etc/goft/goft.yaml --run-once report-upload --no-console
```

Add the line with `crontab -e`, under the account that is to run goft. cron mails what goft prints, which is only what went wrong.

### systemd timer

```ini
# /etc/systemd/system/goft-report.service
[Unit]
Description=goft: report-upload
Wants=network-online.target
After=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/bin/goft -c /etc/goft/goft.yaml --run-once report-upload --no-console
User=svc-transfer
```

```ini
# /etc/systemd/system/goft-report.timer
[Unit]
Description=goft: report-upload at 2:00, Monday to Friday

[Timer]
OnCalendar=Mon..Fri 02:00
# Make up for a run that was missed while the machine was off.
Persistent=true

[Install]
WantedBy=timers.target
```

```bash
sudo systemctl enable --now goft-report.timer
```

`systemctl list-timers` shows the next run, and `journalctl -u goft-report` what went wrong.

### Windows Task Scheduler

From a Command Prompt run as administrator, on one line:

```
schtasks /Create /TN goft-report /SC WEEKLY /D MON,TUE,WED,THU,FRI /ST 02:00 /RU svc-transfer /RP * /TR "C:\goft\goft.exe -c C:\ProgramData\goft\goft.yaml --run-once report-upload --no-console"
```

- `/RP *` asks for the password of the account. The task then also runs while nobody is signed in. The account needs the right to log on as a batch job.
- On a laptop, the task does not start while it runs on battery. Clear *Start the task only if the computer is on AC power* on the *Conditions* tab to change that.
- To make up for missed runs, open the task in Task Scheduler and select *Run task as soon as possible after a scheduled start is missed* on the *Settings* tab.
- The exit status of goft is shown as the task's last result:

  ```
  schtasks /Query /TN goft-report /V /FO LIST
  ```

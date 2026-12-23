# The log

[日本語](logging-ja.md) · [Documentation](README.md)

goft writes its log as JSON Lines: one JSON object per line, always in English. Each job has a log of its own, set by its `log` section; the service has another, set by `service.log`. [Configuration](configuration.md#log) lists the settings.

The examples on this page are one run's records, exactly as goft wrote them but for paths, host names, ports and user names.

## One run, record by record

The run starts with the settings it is about to use, defaults included, so the log alone answers how a file was handled. Passwords appear as `REDACTED`.

```jsonl
{"time":"2026-12-22T06:00:40.501962343+09:00","level":"INFO","msg":"starting","job":"invoice-upload","direction":"send","event":"lifecycle","config":{"file":"/etc/goft/goft.yaml","name":"invoice-upload","local":{"path":"/data/out/invoice"},"remote":{"protocol":"sftp","host":"invoice-sftp","path":"/upload/invoice","port":22,"user":"uploader","password":"REDACTED","known_hosts":"/home/svc-transfer/.ssh/known_hosts","use_ssh_config":false,"connect_timeout":"30s","io_timeout":"5m0s","bandwidth_limit_mibs":0},"recursive":true,"include":["*.csv","*.dat"],"exclude":["*.tmp","*.part",".*"],"max_file_size_mb":1,"poll_interval":"5s","stable_duration":"3s","workers":2,"verify":"hash","on_exists":"skip","post_action":"none","remove_empty_dirs":false,"delete_extraneous":false,"retry":{"max_attempts":3,"interval":"2s","backoff":2},"log":{"path":"/var/log/goft/invoice-upload.log","level":"info","rotation":"size","max_size_mb":100,"max_backups":7,"max_age_days":30,"compress":true}}}
```

A file that was sent. The two hashes are the evidence that it arrived intact:

```jsonl
{"time":"2026-12-22T06:00:43.508871007+09:00","level":"INFO","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G3NP41DY0HKTT3MMHM0M","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"e2d74924f2f51afd","hash_dst":"e2d74924f2f51afd"}
```

A file over `max_file_size_mb`, and one that failed:

```jsonl
{"time":"2026-12-22T06:00:43.502681783+09:00","level":"WARN","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G3NP41DY0HKTT3MMHM0M","event":"transfer","src":"/data/out/invoice/archive.dat","dst":"sftp://invoice-sftp/upload/invoice/archive.dat","protocol":"sftp","bytes":2097152,"duration_ms":0,"verify":"hash","result":"skipped","reason":"size_limit"}
{"time":"2026-12-22T06:00:43.509271542+09:00","level":"ERROR","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G3NP41DY0HKTT3MMHM0M","event":"transfer","src":"/data/out/invoice/restricted/invoice_202608_03.csv","dst":"sftp://invoice-sftp/upload/invoice/restricted/invoice_202608_03.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"failed","error":"permission denied"}
```

The summary of the cycle:

```jsonl
{"time":"2026-12-22T06:00:43.509286547+09:00","level":"INFO","msg":"cycle complete","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G3NP41DY0HKTT3MMHM0M","event":"summary","files":4,"succeeded":2,"skipped":1,"failed":1,"bytes":33,"duration_ms":3006}
```

In later runs the file is already there. The first record below is from `on_exists: skip`. The second is from `on_exists: overwrite`: both sides were compared, and the hashes show that they match.

```jsonl
{"time":"2026-12-22T06:00:46.515284038+09:00","level":"INFO","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G6KPZW5545CEB5YDZ7GW","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"skipped","reason":"already_exists"}
{"time":"2026-12-22T06:00:49.521582132+09:00","level":"INFO","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G9HMA1YKJEA6V4QHKG1F","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"skipped","reason":"identical","hash_src":"e2d74924f2f51afd","hash_dst":"e2d74924f2f51afd"}
```

When the server cannot be reached, a `--run-once` ends like this. The service writes `transfer cycle failed` instead and tries again.

```jsonl
{"time":"2026-12-22T06:00:52.523594116+09:00","level":"ERROR","msg":"run failed","job":"invoice-upload","direction":"send","event":"lifecycle","error":"dial invoice-sftp:22: dial tcp 10.0.4.12:22: connect: connection refused"}
```

## Fields in every record

| Field | Meaning |
|---|---|
| `time` | When it was written, with the time zone |
| `level` | `DEBUG`, `INFO`, `WARN` or `ERROR` |
| `msg` | What happened; see [Records](#records) |
| `event` | The kind of record: `lifecycle`, `service`, `connect`, `scan`, `transfer`, `postaction`, `delete`, `summary` |
| `job`, `direction` | The job. Not in the service's own records. |
| `cycle_id` | The cycle: a ULID, shared by all records of one cycle. It begins with the time the cycle started, so sorting by it sorts the cycles. Records about the process rather than a cycle do not have one. |

## Records

### Transfers

`transfer` is the record that matters most: exactly one per file and cycle, with these fields. `log.fields` can narrow them down.

| Field | Meaning |
|---|---|
| `src`, `dst` | Where the file came from and where it went, in full |
| `protocol` | `sftp`, `ftp`, `ftps`, `smb` or `local` |
| `bytes` | Its size |
| `duration_ms` | How long the last attempt took |
| `verify` | The verification method |
| `result` | `success`, `skipped` or `failed` |
| `reason` | Why it was skipped: `already_exists`, `identical`, `size_limit` or `unchanged` |
| `error` | Why it failed |
| `hash_src`, `hash_dst` | The XXH64 of the source and of the copy, with `verify: hash` |
| `attempt` | The number of attempts, when more than one |
| `rate_mibs` | The transfer rate of a file that was sent. Only at debug level, or when `log.fields` names it. |

Its level is INFO for a file that was sent or skipped, WARN for the first `size_limit` of a file, ERROR for a failure, and DEBUG for `unchanged`.

### All messages

| `msg` | Level | When, and what else it carries |
|---|---|---|
| `starting` | INFO | A job starts. `config` holds its settings. |
| `stopped` | INFO | A job of the service has stopped |
| `interrupted` | WARN | A `--run-once` was stopped before it finished |
| `run failed` | ERROR | A `--run-once` could not run. `error` |
| `could not start` | ERROR | The connection settings could not be resolved. `error` |
| `stopped on an error` | ERROR | A job of the service ended by itself. `error` |
| `service starting`, `service stopping`, `service stopped` | INFO | The service. `config`, `job_files`, `jobs`, `lock_dir` on starting |
| `service could not start` | ERROR | `error` |
| `resolved connection setting` | DEBUG | `field`, `value` and its `source` |
| `scan complete` | DEBUG | `found` files, and how many had `settled` |
| `nothing to transfer` | DEBUG | A cycle with nothing to do. INFO for a job with a `schedule`. |
| `transfer` | see above | The outcome of a file |
| `retrying transfer` | WARN | An attempt failed. `attempt` is the one coming up, `of` the limit, `retry_in_ms` the wait, `error` the reason |
| `step` | DEBUG | One step of a transfer: `step` is `mkdir`, `compare`, `recheck`, `write`, `verify`, `mtime`, `rename` or `postaction`, with its `duration_ms` |
| `could not remove temporary file` | WARN | It stays at the destination. `dst`, `error` |
| `removed empty directory` | INFO | `src` |
| `delete` | INFO, or ERROR | A deletion by `delete_extraneous`. `dst`, `bytes` or `dir`, `result`, `error` |
| `retrying delete` | WARN | As `retrying transfer` |
| `too many files to delete, so none was deleted` | ERROR | `max_delete` was exceeded. `files`, `max_delete`. DEBUG while it stays the same |
| `cycle complete` | INFO | The summary |
| `cycle interrupted` | WARN | The summary of a cycle that was stopped, with `not_started` |
| `dry run complete` | INFO | The summary of a `--dry-run` |
| `transfer cycle failed` | ERROR | A cycle of the service could not run. `error`, `consecutive_failures`, and `retry_in_ms` if it is tried again |
| `waiting for the next run` | INFO | A job with a [`schedule`](schedule.md) waits. `next_run` is the time it runs next |
| `scheduled run missed` | WARN | A run was left out. `due` is the time it was due, `late_ms` how long ago that was. Of several in a row, only the first is recorded |

Warnings about the configuration and the connection are records of their own at WARN, with the warning as the message.

A summary counts `files`, `succeeded`, `skipped`, `failed`, `bytes` sent and `duration_ms`. Where they apply it adds `dirs_removed`, `unchanged`, `deleted`, `deleted_dirs`, `delete_failed` and `delete_refused`.

A cycle that finds nothing to do writes no summary, only DEBUG records, so an idle service does not fill its log. A job with a `schedule` records it at INFO, so that the log shows that the run took place.

## Levels

| Level | What the log holds |
|---|---|
| `error` | Failures only |
| `warn` | Also warnings and retries |
| `info` | Also every file and every summary. This is the level for a record of what was transferred. |
| `debug` | Also each step with its time, and where the connection settings came from |

At debug level, each step of a transfer is recorded with the time it took, so it is clear which one is slow or fails. This is the scan of a cycle, then a file that was compared and found identical:

```jsonl
{"time":"2026-12-22T06:01:01.537105377+09:00","level":"DEBUG","msg":"scan complete","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"scan","found":4,"settled":4}
{"time":"2026-12-22T06:01:01.541980165+09:00","level":"DEBUG","msg":"step","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","step":"mkdir","src":"/data/out/invoice/invoice_202608_01.csv","duration_ms":0}
{"time":"2026-12-22T06:01:01.542272623+09:00","level":"DEBUG","msg":"step","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","step":"compare","src":"/data/out/invoice/invoice_202608_01.csv","duration_ms":0}
{"time":"2026-12-22T06:01:01.542299998+09:00","level":"INFO","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"skipped","reason":"identical","hash_src":"e2d74924f2f51afd","hash_dst":"e2d74924f2f51afd"}
```

And this is a file that failed at the step `write`, because the server did not allow a file to be created in that directory:

```jsonl
{"time":"2026-12-22T06:01:01.542307629+09:00","level":"DEBUG","msg":"step","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","step":"mkdir","src":"/data/out/invoice/restricted/invoice_202608_03.csv","duration_ms":0}
{"time":"2026-12-22T06:01:01.542387672+09:00","level":"DEBUG","msg":"step","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","step":"write","src":"/data/out/invoice/restricted/invoice_202608_03.csv","duration_ms":0,"error":"permission denied"}
{"time":"2026-12-22T06:01:01.542504675+09:00","level":"ERROR","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","src":"/data/out/invoice/restricted/invoice_202608_03.csv","dst":"sftp://invoice-sftp/upload/invoice/restricted/invoice_202608_03.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"failed","error":"permission denied"}
```

`--log-level` overrides the level of every log for one run.

## Files and rotation

Without a `path`, the log goes to stdout, or to stderr while the console output is on. With one, goft creates the directory if needed. If a job's file cannot be written, goft stops with exit status 2 before it transfers anything, and the service does not start.

| `rotation` | The log is written to | A new file is started |
|---|---|---|
| `size` | `goft.log` | when it reaches `max_size_mb` |
| `daily` | `goft-2026-12-22.log` | every day, and at `max_size_mb` |
| `monthly` | `goft-2026-12.log` | every month, and at `max_size_mb` |

A full file is renamed with the time added to its name, and compressed unless `compress: false`. `max_backups` and `max_age_days` decide when old files are deleted; whichever is reached first counts.

- **New log files can be read only by the account goft runs as** (mode 0600). Grant others access if a log shipper runs under another account.
- **Several jobs may share a file**, if their rotation settings are the same. `job` tells their records apart.
- **Two goft processes cannot.** goft [locks the file](service.md#locks) it writes, and a second process is refused with exit status 2 rather than let the two damage each other's records. A job that is run with `--run-once` beside the service therefore needs a `log.path` that no job of the service uses. The same goes for jobs that cron may run at the same time.

## Queries with jq

What failed, and why:

```bash
jq -c 'select(.msg == "transfer" and .result == "failed") | {time, src, error}' invoice-upload.log
```

What happened to one file:

```bash
jq -c 'select((.src // "") | endswith("/invoice_202608_01.csv"))' invoice-upload.log
```

Everything one cycle did:

```bash
jq -c 'select(.cycle_id == "01MAD6G3NP41DY0HKTT3MMHM0M")' invoice-upload.log
```

Files and bytes sent per day:

```bash
jq -rs 'map(select(.msg == "transfer" and .result == "success")) | group_by(.time[:10])[] | [.[0].time[:10], length, (map(.bytes) | add)] | @tsv' invoice-upload.log
```

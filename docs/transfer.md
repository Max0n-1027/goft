# How a file is transferred

[日本語](transfer-ja.md) · [Documentation](README.md)

A cycle looks at the source, picks the files that are ready, transfers them and writes a summary. The service repeats it every `poll_interval`, or [at set times](schedule.md); `--run-once` does it once. Both directions work alike: the *source* is the local directory of a `send` job and the server of a `recv` job, and the *destination* is the other one.

| Step | Settings |
|---|---|
| 1. [List the source and choose files](#choosing-files) | `recursive`, `include`, `exclude` |
| 2. [Wait until they stop changing](#waiting-until-a-file-is-finished) | `stable_duration` |
| 3. [Leave out files that are too large](#the-size-limit) | `max_file_size_mb` |
| 4. [See what is at the destination](#when-the-name-is-taken) | `on_exists` |
| 5. [Send, verify and rename](#sending-and-verifying) | `workers`, `verify` |
| 6. [Deal with the source file](#after-the-transfer) | `post_action`, `move_to` |
| 7. [Remove emptied directories](#emptied-directories) | `remove_empty_dirs` |
| 8. [Delete what the source no longer has](sync.md) | `delete_extraneous`, `max_delete` |

## Choosing files

Only regular files take part. Symbolic links, sockets and devices are ignored.

`include` and `exclude` match the **file name**, not the path. A file has to match one of the `include` patterns and none of the `exclude` patterns. `*` stands for any characters, `?` for one, `[a-z]` for one of a range. Matching is case sensitive on every system: `*.csv` does not match `REPORT.CSV`.

With `recursive: true` goft descends into subdirectories and keeps the same structure at the destination. A directory that matches `exclude` is skipped with everything in it. `include` does not apply to directories.

Setting `exclude` replaces the default list `["*.tmp", "*.part", ".*"]`, so repeat the entries you want to keep. goft's own temporary files, `*.goft.tmp`, are never chosen, whatever the lists say.

## Waiting until a file is finished

A file is taken once its size and modification time have stayed the same for `stable_duration`. goft compares what it sees from one scan to the next. It does not trust the age of the modification time, since tools such as `cp -p` give a file an old time while still writing it.

- **The service** takes a file at the first scan that has seen it unchanged for long enough. With the defaults that is 5 to 10 seconds after the last change.
- **`--run-once`**, and a run at a set time, looks twice, `stable_duration` apart.

If the program writing the files can pause for longer than `stable_duration`, choose a longer one. Better still, have it write under a name that `exclude` covers, such as `*.tmp`, and rename the file when it is done.

An FTP server without `MLSD` lists times only to the minute, so there it is mostly the size that shows a file is still growing. Allow for that in `stable_duration` of a `recv` job.

## The size limit

A file larger than `max_file_size_mb` is skipped with the reason `size_limit`. It is recorded as a warning the first time and at debug level after that, until the file changes.

## When the name is taken

| `on_exists` | What happens when the destination has a file of that name |
|---|---|
| `skip` | The file is not sent (`already_exists`). `post_action` does not run either, so the source stays. |
| `overwrite` | The two files are compared the way `verify` says. One found identical is not sent again (`identical`), but `post_action` runs. A different one is replaced. |
| `update` | It is replaced when its size or modification time differs from the source's. See [Keeping a copy in step](sync.md). |

With `overwrite`, `verify` decides what counts as identical: with `hash` the same content, with `length` merely the same size, and with `none` nothing, so the file is always sent again.

With `skip`, files that stay in the source are looked at again in every cycle. If they are not meant to accumulate there, use `post_action`. A source file that is changed after it was sent is not sent again either; use `overwrite` or `update` for files that are rewritten.

Destination directories that do not exist are created, `remote.path` included.

## Sending and verifying

1. **Write.** The file is written as `<name>.goft.tmp` beside its final name. With `verify: hash` it is hashed on the way.
2. **Check the source.** The number of bytes read has to be the size the file had settled at, and the file has to have the size and modification time it had just before it was read. Otherwise something was still writing to it: the copy is dropped and the file fails. Where an FTP server does not give the time, the size alone decides.
3. **Verify.** `hash` reads the copy back from the destination and compares the hashes; `length` compares the sizes; `none` skips this step.
4. **Set the time**, for `on_exists: update` only.
5. **Rename** to the final name. With `on_exists: skip`, a file that has taken the name in the meantime is left alone and the copy is dropped. Otherwise, if the server refuses to rename onto an existing file, the old file is removed first. Before that, goft renames the new one to another temporary name: on a server that allows no renaming at all, the old file stays.

While a transfer is running, the destination looks like this:

```console
$ ls -1 /upload/invoice        # while the transfer is running
2026-08
invoice_202608_01.csv
invoice_202608_02.csv
statement_202608.dat.goft.tmp

$ ls -1 /upload/invoice        # once it has finished
2026-08
invoice_202608_01.csv
invoice_202608_02.csv
statement_202608.dat
```

The hash is XXH64. It detects damage in transit; it is not a protection against someone altering files on purpose.

`verify: hash` moves each file over the network twice, there and back. Where that costs too much, `length` is the cheap alternative.

## After the transfer

| `post_action` | What happens to the source file |
|---|---|
| `none` | It stays |
| `delete` | It is deleted |
| `move` | It is moved under `move_to`, keeping its path below `local.path`. `send` only. |

`delete` and `move` run after the file has arrived and passed verification. Just before, goft looks at the source once more; one that has changed since it was sent is left alone and the file fails, so nothing unsent is ever lost.

If `move_to` already has a file of that name, the move fails and the source stays. goft does not invent another name.

`move_to` may be on another disk. The file then keeps its modification time and, on Linux and macOS, its permissions, as it does on the same disk.

### Emptied directories

With `remove_empty_dirs`, a subdirectory whose last file this cycle took away is removed, and its parents too if that empties them. `local.path` itself (`remote.path` for a `recv` job) is never removed, nor is a directory that was empty before or has received something new.

```jsonl
{"time":"2026-12-22T06:01:18.059920159+09:00","level":"INFO","msg":"removed empty directory","job":"invoice-archive","direction":"send","cycle_id":"01MAD6H7C305X6GDSVZZSHYE4W","event":"postaction","src":"/data/out/invoice/2026-08/day-01"}
{"time":"2026-12-22T06:01:18.059932135+09:00","level":"INFO","msg":"removed empty directory","job":"invoice-archive","direction":"send","cycle_id":"01MAD6H7C305X6GDSVZZSHYE4W","event":"postaction","src":"/data/out/invoice/2026-08"}
{"time":"2026-12-22T06:01:18.060152825+09:00","level":"INFO","msg":"cycle complete","job":"invoice-archive","direction":"send","cycle_id":"01MAD6H7C305X6GDSVZZSHYE4W","event":"summary","files":2,"succeeded":2,"skipped":0,"failed":0,"bytes":34,"duration_ms":1000,"dirs_removed":2}
```

A directory that cannot be removed is a warning, not a failure.

## Failures and retries

A file that fails is tried again in the same cycle, up to `retry.max_attempts` times in all. The wait before the second attempt is `retry.interval`, and each further wait is `retry.backoff` times the one before: 2 and 4 seconds with the defaults. Every attempt uses a new connection and a temporary name of its own (`<name>.2.goft.tmp`, `<name>.3.goft.tmp`).

```jsonl
{"time":"2026-12-22T06:00:55.52830773+09:00","level":"WARN","msg":"retrying transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GFDCNY8NB4566J1YHH2Y","event":"transfer","src":"/data/out/invoice/invoice_202608_05.csv","attempt":2,"of":3,"retry_in_ms":1000,"error":"sftp: \"rename /upload/invoice/invoice_202608_05.csv.goft.tmp /upload/invoice/invoice_202608_05.csv: file exists\" (SSH_FX_FAILURE) (could not clear the destination first: remove /upload/invoice/invoice_202608_05.csv: sftp: \"remove /upload/invoice/invoice_202608_05.csv: directory not empty\" (SSH_FX_FAILURE))"}
{"time":"2026-12-22T06:00:56.531472163+09:00","level":"WARN","msg":"retrying transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GFDCNY8NB4566J1YHH2Y","event":"transfer","src":"/data/out/invoice/invoice_202608_05.csv","attempt":3,"of":3,"retry_in_ms":2000,"error":"sftp: \"rename /upload/invoice/invoice_202608_05.csv.2.goft.tmp /upload/invoice/invoice_202608_05.csv: file exists\" (SSH_FX_FAILURE) (could not clear the destination first: remove /upload/invoice/invoice_202608_05.csv: sftp: \"remove /upload/invoice/invoice_202608_05.csv: directory not empty\" (SSH_FX_FAILURE))"}
{"time":"2026-12-22T06:00:58.535669184+09:00","level":"ERROR","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GFDCNY8NB4566J1YHH2Y","event":"transfer","src":"/data/out/invoice/invoice_202608_05.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_05.csv","protocol":"sftp","bytes":17,"duration_ms":1,"verify":"hash","result":"failed","error":"sftp: \"rename /upload/invoice/invoice_202608_05.csv.3.goft.tmp /upload/invoice/invoice_202608_05.csv: file exists\" (SSH_FX_FAILURE) (could not clear the destination first: remove /upload/invoice/invoice_202608_05.csv: sftp: \"remove /upload/invoice/invoice_202608_05.csv: directory not empty\" (SSH_FX_FAILURE))","hash_src":"b2d06a1f4fa13583","hash_dst":"b2d06a1f4fa13583","attempt":3}
```

Some failures would only repeat themselves, so they are not retried within the cycle:

- a file that does not exist, a permission that is missing, a name that is taken or not allowed
- a 5xx reply from an FTP server
- a source file that changed during the transfer; the next cycle waits for it to settle again

When only `post_action` fails, only `post_action` is retried; the file is not sent again.

A file that fails does not stop the others. The next cycle finds it still in the source and tries again.

goft removes its temporary file after a failure, over the next connection if this one is gone. If goft was killed, the file stays until a later attempt overwrites it.

## Names a destination cannot hold

**Upper and lower case.** When the destination treats `A.csv` and `a.csv` as one name and the source has both, neither is sent and both fail. Sending them would leave only one. [Upper and lower case](connections.md#upper-and-lower-case) says which destinations goft takes to be like that.

**Windows.** Windows quietly stores some names as something else: `2026:01.csv` ends up in a hidden stream of a file called `2026`, and `report.csv.` loses its last dot. When goft writes to a Windows disk, it refuses such names before writing: those with `: * ? " < > | \` or control characters, those that end in a dot or a space, and reserved ones such as `CON` and `NUL`. The file fails with the reason, and the rest are transferred. A Windows server reached over the network does not get this check.

## Permissions of new files

goft does not copy permissions or ownership.

- In a local directory on Linux or macOS, files are created with mode 0644 and directories with 0755, less the umask.
- On a server, the server decides.
- On Windows, new files inherit the permissions of the directory.

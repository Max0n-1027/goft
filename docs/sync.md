# Keeping a copy in step

[日本語](sync-ja.md) · [Documentation](README.md)

A job normally delivers files: each is sent once. Two settings make it keep a copy instead, as `rsync --times --delete` does. Each cycle then sends only what is new or changed, and deletes what the source no longer has.

```yaml
jobs:
  - name: invoice-mirror
    direction: send
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: backup-sftp
      path: /backup/invoice
    recursive: true
    include: ["*.csv"]
    on_exists: update           # send what is new or changed
    delete_extraneous: true     # delete what the source no longer has
    max_delete: 100             # but never more than 100 files in a cycle
```

Either setting works without the other, and both work in either direction. The copying itself is one way: a change made at the destination is never brought back to the source.

Both need `post_action: none`, since a source that is deleted or moved leaves nothing to compare with.

## What is sent: `on_exists: update`

A file is sent when the destination

- has no file of that name,
- has one of a different size, or
- has one with a different modification time, compared to the second.

Neither file is read to find out. The copy is verified like any other, and then given the source's modification time, which is how the next cycle knows it is unchanged.

This is rsync's default check, and it has the same blind spot: a destination file that was altered with its size and time kept is not noticed. `on_exists: overwrite` with `verify: hash` notices, at the cost of reading every file on both sides in every cycle.

## What is deleted: `delete_extraneous`

After the transfers, goft deletes what the destination has and the source does not. It looks at the destination through the job's own `include`, `exclude` and `recursive`, so it only deletes what the job could have sent. These are kept:

- files the job does not select, such as a `README.txt` with `include: ["*.csv"]`, and directories that `exclude` skips
- everything in subdirectories, without `recursive`
- the copy of a file that is still in the source but not being sent, because it is still changing or over `max_file_size_mb`
- the copy of a file whose name is now a symbolic link in the source, or anything else that is not sent
- goft's temporary files
- a directory with anything left in it
- `remote.path` itself (`local.path` for a `recv` job)

A deletion that fails is retried like a transfer. If it still fails, `--run-once` exits with status 1.

If the server does not let goft list one of the subdirectories, nothing is deleted in that cycle, and the directory is reported as a deletion that failed. A dry run ends with the error. Leave it out with `exclude` if the job has no business there.

The directory has to be this job's alone. goft refuses a configuration in which another enabled job writes to it, or to one inside it or around it, since each would delete the other's files. The same goes for another job's `move_to`, and for a log file that this job would delete.

### Guarding against an empty source: `max_delete`

If the source's disk is not mounted, the source looks empty and everything at the destination looks superfluous. `max_delete` guards against that: when a cycle would delete more files than this, it deletes nothing and records an error. The transfers go ahead.

```console
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  (0 files, 0 B)
3 files to delete, more than max_delete 2 allows: none was deleted
3 files unchanged
```

```jsonl
{"time":"2026-12-22T06:01:22.175839256+09:00","level":"ERROR","msg":"too many files to delete, so none was deleted","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6HBCK59NDNCFRFT2YSJT6","event":"delete","files":3,"max_delete":2}
{"time":"2026-12-22T06:01:22.175857621+09:00","level":"INFO","msg":"cycle complete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6HBCK59NDNCFRFT2YSJT6","event":"summary","files":0,"succeeded":0,"skipped":0,"failed":0,"bytes":0,"duration_ms":1004,"unchanged":3,"deleted":0,"deleted_dirs":0,"delete_refused":3}
```

Choose a number above what a normal cycle deletes and well below what the destination holds. Without `max_delete` there is no limit, and goft warns about it at startup.

The service reports a refusal once, and again when the number of files changes. In between it stays at debug level. Deleting resumes once the source looks right again or the limit is raised.

## Before the first run

`goft test` checks that the destination keeps the modification times it is given. Without that, every file would be sent again in every cycle.

```console
config        /etc/goft/goft.yaml                                OK

job           invoice-mirror                                     send
local         /data/out/invoice                                  OK  readable and writable
resolve       host = backup-sftp                                 (yaml)
resolve       port = 22                                          (yaml)
resolve       user = mirror                                      (yaml)
resolve       password = REDACTED                                (yaml)
resolve       private_key = /home/svc-transfer/.ssh/id_ed25519   (default)
resolve       known_hosts = /home/svc-transfer/.ssh/known_hosts  (yaml)
connect       sftp://backup-sftp:22/backup/invoice               OK
send (write)  writable                                           OK
send (times)  modification times are kept                        OK
```

`--dry-run` compares the two sides and lists what would be sent and deleted:

```console
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  (dry-run)
  2026-08/invoice_202608_03.csv                  17 B
  invoice_202608_01.csv                          17 B
  2026-07/invoice_202607_30.csv                  17 B  delete
  invoice_202607_31.csv                          17 B  delete
  2026-07/                                             delete
2 files, 34 B would be transferred (nothing was sent)
2 files and 1 directories would be deleted
1 files unchanged
```

Here `invoice_202608_01.csv` has changed, `invoice_202608_03.csv` is new, `invoice_202608_02.csv` is unchanged, and the source no longer has the two files from July.

## A run

```console
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  (2 files, 34 B)
[1/2] 2026-08/invoice_202608_03.csv                  17 B  ok          0.0s
[2/2] invoice_202608_01.csv                          17 B  ok          0.0s
[-]   2026-07/invoice_202607_30.csv                  17 B  deleted
[-]   invoice_202607_31.csv                          17 B  deleted
[-]   2026-07/                                             deleted
2 files: 2 transferred (34 B), 0 skipped, 0 failed  in 1.0s
2 files and 1 directories deleted, 0 could not be
1 files unchanged
```

```jsonl
{"time":"2026-12-22T06:01:20.165653798+09:00","level":"INFO","msg":"transfer","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"transfer","src":"/data/out/invoice/2026-08/invoice_202608_03.csv","dst":"sftp://backup-sftp/backup/invoice/2026-08/invoice_202608_03.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"70786bf69f817730","hash_dst":"70786bf69f817730"}
{"time":"2026-12-22T06:01:20.165887369+09:00","level":"INFO","msg":"transfer","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://backup-sftp/backup/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"ca91bcad3bf3aa97","hash_dst":"ca91bcad3bf3aa97"}
{"time":"2026-12-22T06:01:20.165925053+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"delete","dst":"sftp://backup-sftp/backup/invoice/2026-07/invoice_202607_30.csv","bytes":17,"result":"success"}
{"time":"2026-12-22T06:01:20.166081982+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"delete","dst":"sftp://backup-sftp/backup/invoice/invoice_202607_31.csv","bytes":17,"result":"success"}
{"time":"2026-12-22T06:01:20.166164262+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"delete","dst":"sftp://backup-sftp/backup/invoice/2026-07","dir":true,"result":"success"}
{"time":"2026-12-22T06:01:20.166169968+09:00","level":"INFO","msg":"cycle complete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"summary","files":2,"succeeded":2,"skipped":0,"failed":0,"bytes":34,"duration_ms":1003,"unchanged":1,"deleted":2,"deleted_dirs":1}
```

The next run has nothing to do:

```console
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  (0 files, 0 B)
3 files unchanged
```

The service stays quiet about such a cycle, on the console and in the log, unless the log is at debug level or the job has a [`schedule`](schedule.md#in-the-log).

## Requirements by protocol

- **sftp, smb, local**: none.
- **ftp, ftps**, `send`: the server has to accept `MFMT`, or `MDTM` with a time. vsftpd accepts the latter unless `mdtm_write=NO` is set. With neither, every file fails; `goft test` finds that out first.
- **ftp, ftps** without `MLSD`, as with vsftpd: listings give times only to the minute, so goft asks for the time of each file, one request per file and cycle.

# Keeping a copy in step

A goft job normally delivers files: each one is sent once, verified, and then
usually moved or deleted at the source. Two settings make a job keep a copy
instead, the way `rsync --times --delete` does: the destination ends up holding
what the source holds, no more and no less, and a cycle sends only what has
changed since the last one.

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
    on_exists: update          # send what is new or changed, by size and time
    delete_extraneous: true    # delete what the source no longer has
    max_delete: 100            # but never more than 100 files in one cycle
```

`on_exists: update` decides what is sent; `delete_extraneous` decides what is
deleted. Either can be used without the other. Both work in either direction:
a `recv` job keeps a local directory in step with a server, the same way.

Like rsync, this is one way. A file changed at the destination is not copied
back: the next cycle replaces it if it no longer looks like the source, and
deletes it if the source does not have it.

## What counts as changed

`on_exists: update` compares each source file with the destination file of the
same name by size and modification time, which is rsync's quick check. A file
is sent when the destination has no file of that name, or one of another size,
or one whose time differs from the source's. Neither file is read to decide.

The copy is then given the source's modification time, after it is verified
and before it is renamed onto its real name, so a file never stands under its
real name without it. That is what makes the next cycle find it unchanged: a
copy whose size and time match the source's is left alone.

Times are compared to the second. SFTP and FTP carry whole seconds, so a
source time of `09:30:00.6` is kept as `09:30:00` there; comparing anything
finer would find every such copy changed on every cycle.

The quick check trusts size and time, as rsync does by default. A destination
file rewritten behind goft's back with the same size and its time put back is
not noticed. `on_exists: overwrite` reads both sides whenever a file of that
name exists — with `verify: hash`, all of both of them — and suits a job where
that matters more than the cost of reading every file on every cycle.

What is sent is verified as any other transfer is, with `verify`.

## What is deleted

With `delete_extraneous`, each cycle also lists the destination and deletes
every file and directory there that the source does not have. The destination
is looked at through the job's own selection — `include`, `exclude` and
`recursive` — so a job only ever deletes what it would itself have sent:

- **A name the job does not select is never deleted.** With `include:
  ["*.csv"]`, a `README.txt` at the destination is not the job's to delete. A
  directory `exclude` prunes, such as `.snapshot` under the default `.*`, is not
  even looked into.
- **goft's own temporary files are never deleted**, since no selection ever
  includes them.
- **Without `recursive`, only the top level is looked at.** Subdirectories at
  the destination are left alone, as they are at the source.
- **A file the source has but is not sending yet keeps its copy**: one still
  settling, or one over `max_file_size_mb`. Being unsent is not the same as
  being gone.
- **A directory is deleted only when nothing is left in it.** Files are deleted
  first, then directories, deepest first. A directory that still holds
  something the job does not select, or that something was written to in the
  meantime, is left where it is, and it is listed to find that out.
- **The destination root is never deleted**, and a destination that does not
  exist yet has nothing to delete.

Deleting comes after the transfers, so the destination keeps its old files
until the new ones are in place.

A file deleted is recorded as `delete` in the log, and on the console as `[-]`.
A deletion that fails is retried like a transfer: a dropped connection is
worth another go, a permission error is not. One that still fails is recorded
as an error, its directory is left alone, and a run with `--run-once` exits 1.

A name that is a file on one side and a directory on the other is sorted out
over two cycles: the first deletes what is in the way, and the next sends what
belongs there.

### `max_delete`

A source that looks empty — a disk that failed to mount, a share that came up
empty, an `include` that was mistyped — would have everything at the
destination deleted. `max_delete` puts a limit on that: when a cycle finds more
files to delete than it allows, it deletes nothing at all and records an error,
and a run with `--run-once` exits 1. The transfers go ahead as usual.

```
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  (0 files, 0 B)
3 files to delete, more than max_delete 2 allows: none was deleted
3 files unchanged
```

```jsonl
{"time":"2026-12-19T21:09:05.627892863+09:00","level":"ERROR","msg":"too many files to delete, so none was deleted","job":"invoice-mirror","direction":"send","cycle_id":"01MA7399BGJDT2FMBJPGAFGPBS","event":"delete","files":3,"max_delete":2}
```

Only files are counted; directories follow from them. 0, the default, is no
limit, which goft warns about at startup. Choose a number above what a normal
cycle deletes and well below what the destination holds.

A watching job says so once. While the same number of files stands to be
deleted, later cycles record the refusal at debug level and the console stays
quiet; when the number changes, it is reported again. Once the source looks
right again, or `max_delete` is raised, the deletions go ahead.

## Before the first run

`goft test` checks that the destination keeps the times goft gives it, for a
`send` job with `on_exists: update`; a `recv` job sets them on this machine,
which always can. It writes an empty file, sets its time, reads the
time back and deletes the file:

```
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

A server that cannot set a time, or gives back another, fails here rather than
at the first transfer.

`--dry-run` reads the destination for such a job, so it shows what would be
sent and what would be deleted, and touches nothing:

```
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

Here `invoice_202608_01.csv` was corrected after it was last copied,
`invoice_202608_03.csv` is new, and `invoice_202608_02.csv` is as it was. The
destination still holds two files from July that the source no longer has.

## A run

```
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

The log records each transfer as usual, each deletion with the path it
deleted, and the counts in the summary:

```jsonl
{"time":"2026-12-19T21:09:03.617718615+09:00","level":"INFO","msg":"transfer","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"transfer","src":"/data/out/invoice/2026-08/invoice_202608_03.csv","dst":"sftp://backup-sftp/backup/invoice/2026-08/invoice_202608_03.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"70786bf69f817730","hash_dst":"70786bf69f817730"}
{"time":"2026-12-19T21:09:03.61819099+09:00","level":"INFO","msg":"transfer","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://backup-sftp/backup/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"ca91bcad3bf3aa97","hash_dst":"ca91bcad3bf3aa97"}
{"time":"2026-12-19T21:09:03.618275495+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"delete","dst":"sftp://backup-sftp/backup/invoice/2026-07/invoice_202607_30.csv","bytes":17,"result":"success"}
{"time":"2026-12-19T21:09:03.61832851+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"delete","dst":"sftp://backup-sftp/backup/invoice/invoice_202607_31.csv","bytes":17,"result":"success"}
{"time":"2026-12-19T21:09:03.618487609+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"delete","dst":"sftp://backup-sftp/backup/invoice/2026-07","dir":true,"result":"success"}
{"time":"2026-12-19T21:09:03.61849876+09:00","level":"INFO","msg":"cycle complete","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"summary","files":2,"succeeded":2,"skipped":0,"failed":0,"bytes":34,"duration_ms":1004,"unchanged":1,"deleted":2,"deleted_dirs":1}
```

A directory's record carries `"dir":true` instead of `bytes`. A deletion that
failed is recorded at error level with `"result":"failed"` and its `error`.
The summary has `unchanged` for an `on_exists: update` job, and `deleted` and
`deleted_dirs` for a `delete_extraneous` one; `delete_failed` and
`delete_refused` appear only when something could not be deleted or was held
back by `max_delete`.

A file found unchanged is recorded at debug level, as `"result":"skipped"`
with `"reason":"unchanged"`, so a log at info level is not filled with every
file on every cycle.

## Nothing to do

Most cycles of a job like this find nothing changed and nothing to delete. Such
a cycle writes nothing to the log above debug level, and a watching job prints
nothing on the console. A run with `--run-once` says which job it was and how
many files it found up to date:

```
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  (0 files, 0 B)
3 files unchanged
```

Deciding costs listings and nothing more: the source's, as for any job, and the
destination's — the directories files would be sent to, and with
`delete_extraneous` all of it. No file is read, except on an FTP server that
lists times only to the minute: see below.

## Protocols

- **sftp**, **smb** and **local** list times to the second and set them with
  the protocol's own request.
- **ftp** and **ftps** list exact times only with `MLSD`. A server without it,
  vsftpd among them, lists times to the minute — or only to the day for an
  older file — so goft asks it for the time with `MDTM` instead, one request
  per file on every cycle: a `send` job for each file whose size matches its
  copy, a `recv` job for every file, since the source's own time is what the
  copy is given. Setting a time needs `MFMT`, or `MDTM` given a time, which
  vsftpd allows unless `mdtm_write=NO`. A server with neither cannot keep a
  copy's time: every file sent to it fails, and `goft test` fails it first.
- A `recv` job sets times on this machine, which always can.

## Restrictions

- **`post_action` must be `none`.** A job that deletes or moves its source
  files would leave nothing to compare against, and `delete_extraneous` would
  then delete each copy right after sending it. Both settings are refused
  otherwise.
- **No other job may write where a deleting job does.** When two enabled jobs
  write to destinations where one contains the other, and either has
  `delete_extraneous`, the configuration is refused: each would delete what the
  other writes.
- `max_delete` without `delete_extraneous` is a configuration error, as is a
  negative one.
- On a destination that does not tell case apart — a Windows or macOS disk, an
  SMB share, or a server marked `remote.case_insensitive: true` — names are
  matched ignoring case, so `Invoice.csv` at the source keeps `invoice.csv` at
  the destination rather than having it deleted.

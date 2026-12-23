# ログ

[English](logging.md) · [ドキュメント](README-ja.md)

goft はログを JSON Lines で書きます。1行が1つの JSON オブジェクトで、常に英語です。ジョブごとのログは各ジョブの `log` で、サービス自身のログは `service.log` で設定します。設定の一覧は[設定](configuration-ja.md#ログ)にあります。

このページの例は、実際の実行で goft が書いたレコードです。パス・ホスト名・ポート・ユーザー名だけを書き換えています。

## 1回の実行をレコードごとに見る

最初に、これから使う設定を既定値も含めて記録します。ファイルがどう扱われたかは、ログだけで説明できます。パスワードは `REDACTED` と書きます。

```jsonl
{"time":"2026-12-22T06:00:40.501962343+09:00","level":"INFO","msg":"starting","job":"invoice-upload","direction":"send","event":"lifecycle","config":{"file":"/etc/goft/goft.yaml","name":"invoice-upload","local":{"path":"/data/out/invoice"},"remote":{"protocol":"sftp","host":"invoice-sftp","path":"/upload/invoice","port":22,"user":"uploader","password":"REDACTED","known_hosts":"/home/svc-transfer/.ssh/known_hosts","use_ssh_config":false,"connect_timeout":"30s","io_timeout":"5m0s","bandwidth_limit_mibs":0},"recursive":true,"include":["*.csv","*.dat"],"exclude":["*.tmp","*.part",".*"],"max_file_size_mb":1,"poll_interval":"5s","stable_duration":"3s","workers":2,"verify":"hash","on_exists":"skip","post_action":"none","remove_empty_dirs":false,"delete_extraneous":false,"retry":{"max_attempts":3,"interval":"2s","backoff":2},"log":{"path":"/var/log/goft/invoice-upload.log","level":"info","rotation":"size","max_size_mb":100,"max_backups":7,"max_age_days":30,"compress":true}}}
```

転送したファイルです。2つのハッシュが、そのまま届いた証拠になります。

```jsonl
{"time":"2026-12-22T06:00:43.508871007+09:00","level":"INFO","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G3NP41DY0HKTT3MMHM0M","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"e2d74924f2f51afd","hash_dst":"e2d74924f2f51afd"}
```

`max_file_size_mb` を超えたファイルと、失敗したファイルです。

```jsonl
{"time":"2026-12-22T06:00:43.502681783+09:00","level":"WARN","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G3NP41DY0HKTT3MMHM0M","event":"transfer","src":"/data/out/invoice/archive.dat","dst":"sftp://invoice-sftp/upload/invoice/archive.dat","protocol":"sftp","bytes":2097152,"duration_ms":0,"verify":"hash","result":"skipped","reason":"size_limit"}
{"time":"2026-12-22T06:00:43.509271542+09:00","level":"ERROR","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G3NP41DY0HKTT3MMHM0M","event":"transfer","src":"/data/out/invoice/restricted/invoice_202608_03.csv","dst":"sftp://invoice-sftp/upload/invoice/restricted/invoice_202608_03.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"failed","error":"permission denied"}
```

周期のまとめです。

```jsonl
{"time":"2026-12-22T06:00:43.509286547+09:00","level":"INFO","msg":"cycle complete","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G3NP41DY0HKTT3MMHM0M","event":"summary","files":4,"succeeded":2,"skipped":1,"failed":1,"bytes":33,"duration_ms":3006}
```

2回目以降の実行では、ファイルがすでにあります。次の1行目は `on_exists: skip` の場合です。2行目の `on_exists: overwrite` では両側を比べていて、同じ内容だったことがハッシュで分かります。

```jsonl
{"time":"2026-12-22T06:00:46.515284038+09:00","level":"INFO","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G6KPZW5545CEB5YDZ7GW","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"skipped","reason":"already_exists"}
{"time":"2026-12-22T06:00:49.521582132+09:00","level":"INFO","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6G9HMA1YKJEA6V4QHKG1F","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"skipped","reason":"identical","hash_src":"e2d74924f2f51afd","hash_dst":"e2d74924f2f51afd"}
```

サーバーに接続できなければ、`--run-once` は次のように終わります。サービスは代わりに `transfer cycle failed` を書き、もう一度試します。

```jsonl
{"time":"2026-12-22T06:00:52.523594116+09:00","level":"ERROR","msg":"run failed","job":"invoice-upload","direction":"send","event":"lifecycle","error":"dial invoice-sftp:22: dial tcp 10.0.4.12:22: connect: connection refused"}
```

## すべてのレコードにある項目

| 項目 | 意味 |
|---|---|
| `time` | 書いた日時（タイムゾーン付き） |
| `level` | `DEBUG`・`INFO`・`WARN`・`ERROR` |
| `msg` | 何が起きたか。[レコードの種類](#レコードの種類)を参照 |
| `event` | レコードの分類。`lifecycle`・`service`・`connect`・`scan`・`transfer`・`postaction`・`delete`・`summary` |
| `job`, `direction` | どのジョブか。サービス自身のレコードにはない |
| `cycle_id` | どの周期か。同じ周期のレコードはすべて同じ ULID を持つ。周期の開始時刻で始まるので、並べ替えれば周期の順になる。周期ではなくプロセスについてのレコードにはない |

## レコードの種類

### 転送

最も重要なのは `transfer` です。1周期につき、1ファイルに必ず1つ書きます。項目は次のとおりで、`log.fields` で絞り込めます。

| 項目 | 意味 |
|---|---|
| `src`, `dst` | 転送元と転送先のフルパス |
| `protocol` | `sftp`・`ftp`・`ftps`・`smb`・`local` |
| `bytes` | サイズ |
| `duration_ms` | 最後の試行にかかった時間 |
| `verify` | 検証の方法 |
| `result` | `success`・`skipped`・`failed` |
| `reason` | スキップした理由。`already_exists`・`identical`・`size_limit`・`unchanged` |
| `error` | 失敗した理由 |
| `hash_src`, `hash_dst` | 転送元とコピーの XXH64。`verify: hash` のとき |
| `attempt` | 試行した回数。2回以上のとき |
| `rate_mibs` | 送ったファイルの転送速度。debug レベルか、`log.fields` に書いたときだけ |

レベルは、転送またはスキップしたファイルが INFO、最初の `size_limit` が WARN、失敗が ERROR、`unchanged` が DEBUG です。

### すべてのメッセージ

| `msg` | レベル | いつ書くか、ほかに何を持つか |
|---|---|---|
| `starting` | INFO | ジョブを始めた。`config` に設定を持つ |
| `stopped` | INFO | サービスのジョブが止まった |
| `interrupted` | WARN | `--run-once` が途中で止められた |
| `run failed` | ERROR | `--run-once` を実行できなかった。`error` |
| `could not start` | ERROR | 接続の設定を決められなかった。`error` |
| `stopped on an error` | ERROR | サービスのジョブが自分から終わった。`error` |
| `service starting`、`service stopping`、`service stopped` | INFO | サービスの状態。開始時は `config`・`job_files`・`jobs`・`lock_dir` を持つ |
| `service could not start` | ERROR | `error` |
| `resolved connection setting` | DEBUG | `field`、`value` と、その出どころの `source` |
| `scan complete` | DEBUG | 見つけた数 `found` と、書き終わっていた数 `settled` |
| `nothing to transfer` | DEBUG | することのなかった周期。`schedule` のあるジョブでは INFO |
| `transfer` | 上を参照 | ファイルの結果 |
| `retrying transfer` | WARN | 試行が失敗した。`attempt` は次が何回目か、`of` は上限、`retry_in_ms` は待ち時間、`error` は理由 |
| `step` | DEBUG | 転送の1つの手順。`step` は `mkdir`・`compare`・`recheck`・`write`・`verify`・`mtime`・`rename`・`postaction` のどれか。`duration_ms` を持つ |
| `could not remove temporary file` | WARN | 一時ファイルが転送先に残っている。`dst`、`error` |
| `removed empty directory` | INFO | `src` |
| `delete` | INFO か ERROR | `delete_extraneous` による削除。`dst`、`bytes` か `dir`、`result`、`error` |
| `retrying delete` | WARN | `retrying transfer` と同じ |
| `too many files to delete, so none was deleted` | ERROR | `max_delete` を超えた。`files`、`max_delete`。同じ状態が続く間は DEBUG |
| `cycle complete` | INFO | まとめ |
| `cycle interrupted` | WARN | 途中で止めた周期のまとめ。`not_started` を持つ |
| `dry run complete` | INFO | `--dry-run` のまとめ |
| `transfer cycle failed` | ERROR | サービスの周期を実行できなかった。`error`、`consecutive_failures` と、もう一度試すなら `retry_in_ms` |
| `waiting for the next run` | INFO | [`schedule`](schedule-ja.md) のあるジョブが待っている。`next_run` は次に動く時刻 |
| `scheduled run missed` | WARN | 予定の回を実行しなかった。`due` は予定の時刻、`late_ms` はそれから過ぎた時間。続けて逃したときは、最初の回だけを記録する |

設定や接続についての警告は、それぞれ1つのレコードとして WARN で書きます。`msg` が警告の文章そのものになります。

まとめは、`files`・`succeeded`・`skipped`・`failed` の数、送った `bytes`、`duration_ms` を持ちます。必要に応じて、`dirs_removed`・`unchanged`・`deleted`・`deleted_dirs`・`delete_failed`・`delete_refused` が加わります。

することがなかった周期は、まとめを書かず、DEBUG のレコードだけを書きます。待っているだけのサービスがログを増やすことはありません。`schedule` のあるジョブでは、その回が動いたことが分かるように INFO で書きます。

## レベル

| レベル | ログに残るもの |
|---|---|
| `error` | 失敗だけ |
| `warn` | さらに、警告と再試行 |
| `info` | さらに、すべてのファイルとまとめ。転送の記録として残すならこのレベル |
| `debug` | さらに、手順ごとの時間と、接続の設定の出どころ |

debug レベルでは、転送の手順ごとに、かかった時間を記録します。どの手順が遅いか、どこで失敗したかが分かります。次は、周期の最初にファイルを探した記録と、比べた結果同じだったファイルの記録です。

```jsonl
{"time":"2026-12-22T06:01:01.537105377+09:00","level":"DEBUG","msg":"scan complete","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"scan","found":4,"settled":4}
{"time":"2026-12-22T06:01:01.541980165+09:00","level":"DEBUG","msg":"step","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","step":"mkdir","src":"/data/out/invoice/invoice_202608_01.csv","duration_ms":0}
{"time":"2026-12-22T06:01:01.542272623+09:00","level":"DEBUG","msg":"step","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","step":"compare","src":"/data/out/invoice/invoice_202608_01.csv","duration_ms":0}
{"time":"2026-12-22T06:01:01.542299998+09:00","level":"INFO","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"skipped","reason":"identical","hash_src":"e2d74924f2f51afd","hash_dst":"e2d74924f2f51afd"}
```

次は失敗したファイルです。手順 `write` で失敗しています。サーバーが、そのディレクトリにファイルを作ることを許可しなかったためです。

```jsonl
{"time":"2026-12-22T06:01:01.542307629+09:00","level":"DEBUG","msg":"step","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","step":"mkdir","src":"/data/out/invoice/restricted/invoice_202608_03.csv","duration_ms":0}
{"time":"2026-12-22T06:01:01.542387672+09:00","level":"DEBUG","msg":"step","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","step":"write","src":"/data/out/invoice/restricted/invoice_202608_03.csv","duration_ms":0,"error":"permission denied"}
{"time":"2026-12-22T06:01:01.542504675+09:00","level":"ERROR","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GN983DC3XQ9WRPACKGET","event":"transfer","src":"/data/out/invoice/restricted/invoice_202608_03.csv","dst":"sftp://invoice-sftp/upload/invoice/restricted/invoice_202608_03.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"failed","error":"permission denied"}
```

`--log-level` を付けると、その実行ではすべてのログのレベルを置き換えます。

## ファイルとローテーション

`path` がなければ、ログは標準出力に出ます。画面表示が有効な間は標準エラー出力です。`path` があれば、必要に応じてディレクトリを作ります。ジョブのログファイルに書き込めなければ、goft は何も転送せずに終了コード 2 で終わり、サービスも起動しません。

| `rotation` | 書き込むファイル | 新しいファイルに切り替わるとき |
|---|---|---|
| `size` | `goft.log` | `max_size_mb` に達したとき |
| `daily` | `goft-2026-12-22.log` | 日が変わったときと、`max_size_mb` に達したとき |
| `monthly` | `goft-2026-12.log` | 月が変わったときと、`max_size_mb` に達したとき |

いっぱいになったファイルには名前に日時が付き、`compress: false` でなければ圧縮されます。古いファイルは `max_backups` か `max_age_days` のどちらかを超えると削除します。

- **新しいログファイルを読めるのは、goft を動かすアカウントだけです**（モード 0600）。ログを収集するプログラムが別のアカウントで動くなら、読み取りの権限を与えてください。
- **複数のジョブで1つのファイルを共有できます。** ローテーションの設定が同じであることが条件です。どのジョブのレコードかは `job` で分かります。
- **2つの goft プロセスでは共有できません。** goft は書き込む[ファイルをロックする](service-ja.md#ロック)ので、2つ目のプロセスは終了コード 2 で拒否されます。互いのレコードを壊さないためです。サービスの稼働中に `--run-once` で動かすジョブには、サービスのどのジョブも使っていない `log.path` を設定してください。cron で同時に動く可能性のあるジョブ同士も同じです。

## jq で調べる

失敗したファイルとその理由:

```bash
jq -c 'select(.msg == "transfer" and .result == "failed") | {time, src, error}' invoice-upload.log
```

1つのファイルに起きたこと:

```bash
jq -c 'select((.src // "") | endswith("/invoice_202608_01.csv"))' invoice-upload.log
```

1つの周期で行ったすべてのこと:

```bash
jq -c 'select(.cycle_id == "01MAD6G3NP41DY0HKTT3MMHM0M")' invoice-upload.log
```

1日ごとの、送ったファイルの数とバイト数:

```bash
jq -rs 'map(select(.msg == "transfer" and .result == "success")) | group_by(.time[:10])[] | [.[0].time[:10], length, (map(.bytes) | add)] | @tsv' invoice-upload.log
```

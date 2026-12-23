# 転送先を同じ状態に保つ

[English](sync.md) · [ドキュメント](README-ja.md)

ジョブは普通、ファイルを届けるために使います。1つのファイルを送るのは1回だけです。次の2つの設定を使うと、`rsync --times --delete` のように、転送先を転送元と同じ状態に保てます。周期ごとに、新しいものと変わったものだけを送り、転送元にもうないものを削除します。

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
    on_exists: update           # 新しいもの、変わったものを送る
    delete_extraneous: true     # 転送元にもうないものを削除する
    max_delete: 100             # ただし1周期に 100 ファイルまで
```

どちらか一方だけでも、どちらの向きでも使えます。コピーは一方向です。転送先で行った変更が転送元に戻ることはありません。

どちらも `post_action: none` が必要です。転送元を削除・移動してしまうと、比べる相手がなくなるためです。

## 何を送るか: `on_exists: update`

転送先が次のどれかに当てはまるとき、そのファイルを送ります。

- 同じ名前のファイルがない
- サイズが違う
- 更新日時が違う（秒単位で比べます）

判断するためにファイルを読むことはありません。送ったコピーは普段どおりに検証し、転送元と同じ更新日時を付けます。次の周期では、これを見て変更がないと判断します。

これは rsync の既定の比べ方と同じで、弱点も同じです。転送先のファイルがサイズも日時も同じまま書き換えられていれば、気づきません。`on_exists: overwrite` と `verify: hash` の組み合わせなら気づきますが、周期のたびに両側の全ファイルを読むことになります。

## 何を削除するか: `delete_extraneous`

転送が終わった後、転送先にあって転送元にないものを削除します。転送先も、ジョブの `include`・`exclude`・`recursive` に従って調べます。そのため、削除するのはこのジョブが送るはずのものだけです。次のものは残します。

- ジョブの対象にならないファイル（`include: ["*.csv"]` のときの `README.txt` など）と、`exclude` で除外するディレクトリ
- `recursive` がないときの、サブディレクトリの中身
- 転送元にあるが、まだ変わり続けている、または `max_file_size_mb` を超えているために送っていないファイルのコピー
- 転送元で、同じ名前がシンボリックリンクなど、送らないものに変わったファイルのコピー
- goft の一時ファイル
- 何か残っているディレクトリ
- `remote.path` 自体（`recv` のジョブでは `local.path`）

削除に失敗したときは、転送と同じように再試行します。それでも削除できなければ、`--run-once` は終了コード 1 で終わります。

サーバーがサブディレクトリの1つでも一覧を許可しなければ、その周期では何も削除せず、そのディレクトリを削除の失敗として報告します。`--dry-run` は、そのエラーで終わります。ジョブに関係のないディレクトリなら、`exclude` で除外してください。

このディレクトリは、このジョブ専用にしてください。有効なほかのジョブが、同じディレクトリや、その中か外側のディレクトリに書き込む設定は、互いのファイルを削除してしまうため、起動時にエラーになります。ほかのジョブの `move_to` がある場合と、このジョブが削除してしまうログファイルがある場合も同じです。

### 転送元が空に見えるときの備え: `max_delete`

転送元のディスクがマウントされていないと、転送元は空に見え、転送先にあるすべてが余分なファイルに見えます。`max_delete` はこれに備えるものです。1周期で削除するファイルがこの数を超えるときは、1つも削除せずにエラーを記録します。転送は行います。

```console
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  （0 件、0 B）
削除対象が 3 件あり max_delete 2 を超えるため、1 件も削除しませんでした
3 件は変更なし
```

```jsonl
{"time":"2026-12-22T06:01:22.175839256+09:00","level":"ERROR","msg":"too many files to delete, so none was deleted","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6HBCK59NDNCFRFT2YSJT6","event":"delete","files":3,"max_delete":2}
{"time":"2026-12-22T06:01:22.175857621+09:00","level":"INFO","msg":"cycle complete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6HBCK59NDNCFRFT2YSJT6","event":"summary","files":0,"succeeded":0,"skipped":0,"failed":0,"bytes":0,"duration_ms":1004,"unchanged":3,"deleted":0,"deleted_dirs":0,"delete_refused":3}
```

普段の周期で削除する数より大きく、転送先にあるファイルの数より十分に小さい値にしてください。`max_delete` がなければ無制限になり、起動時に警告を出します。

サービスは、削除をやめたことを最初に1回報告し、対象の数が変わればまた報告します。その間は debug レベルで記録します。転送元が元どおりになるか上限を上げれば、削除を再開します。

## 最初に実行する前に

`goft test` は、転送先が設定した更新日時を保つかどうかを確かめます。保たないと、周期のたびに全ファイルを送り直すことになります。

```console
設定              /etc/goft/goft.yaml                                OK

ジョブ            invoice-mirror                                     send
ローカル          /data/out/invoice                                  OK  読み書き可能
解決              host = backup-sftp                                 (yaml)
解決              port = 22                                          (yaml)
解決              user = mirror                                      (yaml)
解決              password = REDACTED                                (yaml)
解決              private_key = /home/svc-transfer/.ssh/id_ed25519   (default)
解決              known_hosts = /home/svc-transfer/.ssh/known_hosts  (yaml)
接続              sftp://backup-sftp:22/backup/invoice               OK
送信（書込）      書き込み可能                                       OK
送信（更新日時）  更新日時を保持できます                             OK
```

`--dry-run` は両側を比べ、送るものと削除するものを一覧にします。

```console
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  （ドライラン）
  2026-08/invoice_202608_03.csv                  17 B
  invoice_202608_01.csv                          17 B
  2026-07/invoice_202607_30.csv                  17 B  削除
  invoice_202607_31.csv                          17 B  削除
  2026-07/                                             削除
2 件、34 B を転送する予定です（何も送っていません）
ファイル 2 件とディレクトリ 1 件を削除する予定です
1 件は変更なし
```

この例では、`invoice_202608_01.csv` が変わり、`invoice_202608_03.csv` が増え、`invoice_202608_02.csv` は変わっていません。7月の2つのファイルは、転送元にもうありません。

## 実行の例

```console
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  （2 件、34 B）
[1/2] 2026-08/invoice_202608_03.csv                  17 B  完了        0.0s
[2/2] invoice_202608_01.csv                          17 B  完了        0.0s
[-]   2026-07/invoice_202607_30.csv                  17 B  削除済み
[-]   invoice_202607_31.csv                          17 B  削除済み
[-]   2026-07/                                             削除済み
2 件: 転送 2（34 B）、スキップ 0、失敗 0  1.0 秒
ファイル 2 件とディレクトリ 1 件を削除、0 件は削除できませんでした
1 件は変更なし
```

```jsonl
{"time":"2026-12-22T06:01:20.165653798+09:00","level":"INFO","msg":"transfer","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"transfer","src":"/data/out/invoice/2026-08/invoice_202608_03.csv","dst":"sftp://backup-sftp/backup/invoice/2026-08/invoice_202608_03.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"70786bf69f817730","hash_dst":"70786bf69f817730"}
{"time":"2026-12-22T06:01:20.165887369+09:00","level":"INFO","msg":"transfer","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://backup-sftp/backup/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"ca91bcad3bf3aa97","hash_dst":"ca91bcad3bf3aa97"}
{"time":"2026-12-22T06:01:20.165925053+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"delete","dst":"sftp://backup-sftp/backup/invoice/2026-07/invoice_202607_30.csv","bytes":17,"result":"success"}
{"time":"2026-12-22T06:01:20.166081982+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"delete","dst":"sftp://backup-sftp/backup/invoice/invoice_202607_31.csv","bytes":17,"result":"success"}
{"time":"2026-12-22T06:01:20.166164262+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"delete","dst":"sftp://backup-sftp/backup/invoice/2026-07","dir":true,"result":"success"}
{"time":"2026-12-22T06:01:20.166169968+09:00","level":"INFO","msg":"cycle complete","job":"invoice-mirror","direction":"send","cycle_id":"01MAD6H9DTPDNNWZ49M5G7PP0Z","event":"summary","files":2,"succeeded":2,"skipped":0,"failed":0,"bytes":34,"duration_ms":1003,"unchanged":1,"deleted":2,"deleted_dirs":1}
```

次の実行では、することがありません。

```console
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  （0 件、0 B）
3 件は変更なし
```

サービスは、このような周期では画面にもログにも何も書きません。debug レベルのログと、[`schedule`](schedule-ja.md#ログ) のあるジョブのログには書きます。

## プロトコルごとの条件

- **sftp、smb、local**: 条件はありません。
- **ftp、ftps の `send`**: サーバーが `MFMT` か、日時付きの `MDTM` に対応している必要があります。vsftpd は、`mdtm_write=NO` を設定していなければ後者に対応しています。どちらにも対応していなければ、すべてのファイルが失敗します。`goft test` で事前に分かります。
- **`MLSD` のない ftp、ftps**（vsftpd など）: 一覧で得られる日時が分単位なので、ファイルごとに日時を問い合わせます。周期ごとに、1ファイルにつき1回の要求が増えます。

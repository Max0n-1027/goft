# ファイルが転送される流れ

[English](transfer.md) · [ドキュメント](README-ja.md)

1つの周期では、転送元を調べ、準備のできたファイルを選び、転送し、まとめを記録します。サービスはこれを `poll_interval` ごと、または[決まった時刻](schedule-ja.md)に繰り返し、`--run-once` は1回だけ行います。どちらの向きでも動作は同じです。このページの**転送元**は、`send` のジョブではローカルのディレクトリ、`recv` のジョブではサーバーのことで、**転送先**はその反対側です。

| 手順 | 設定 |
|---|---|
| 1. [転送元を一覧して対象を選ぶ](#対象のファイルを選ぶ) | `recursive`, `include`, `exclude` |
| 2. [変わらなくなるまで待つ](#書き終わるまで待つ) | `stable_duration` |
| 3. [大きすぎるファイルを除く](#サイズの上限) | `max_file_size_mb` |
| 4. [転送先に何があるかを見る](#同じ名前のファイルがあるとき) | `on_exists` |
| 5. [送り、検証し、名前を変える](#送信と検証) | `workers`, `verify` |
| 6. [転送元のファイルを片付ける](#転送した後) | `post_action`, `move_to` |
| 7. [空になったディレクトリを削除する](#空になったディレクトリ) | `remove_empty_dirs` |
| 8. [転送元にないファイルを削除する](sync-ja.md) | `delete_extraneous`, `max_delete` |

## 対象のファイルを選ぶ

対象は通常のファイルだけです。シンボリックリンク、ソケット、デバイスは無視します。

`include` と `exclude` は、パスではなく**ファイル名**と比べます。`include` のどれかに一致し、`exclude` のどれにも一致しないファイルが対象です。`*` は任意の文字列、`?` は任意の1文字、`[a-z]` は範囲内の1文字を表します。どの OS でも大文字と小文字を区別するので、`*.csv` は `REPORT.CSV` に一致しません。

`recursive: true` ならサブディレクトリの中も調べ、転送先でも同じ構成にします。`exclude` に一致するディレクトリは、中身ごと除外します。`include` はディレクトリには使いません。

`exclude` を書くと、既定のリスト `["*.tmp", "*.part", ".*"]` と置き換わります。残したいパターンは書き直してください。goft 自身の一時ファイル `*.goft.tmp` は、リストに何を書いても対象になりません。

## 書き終わるまで待つ

サイズと更新日時が `stable_duration` の間変わらなければ、書き終わったとみなします。goft は、調べるたびに前回の状態と比べます。更新日時の古さだけでは判断しません。`cp -p` のようなツールは、書いている途中のファイルにも古い日時を付けるためです。

- **サービス**は、十分な時間変わらなかったと確認できた最初の周期でファイルを取ります。既定の設定では、最後に変わってから 5〜10 秒後です。
- **`--run-once`** と、決まった時刻に動くジョブは、`stable_duration` の間を置いて2回調べます。

ファイルを書くプログラムが `stable_duration` より長く止まることがあるなら、値を大きくしてください。書いている間は `*.tmp` のように `exclude` に一致する名前にしておき、書き終わってから名前を変えられれば、より確実です。

`MLSD` に対応していない FTP サーバーは、日時を分単位でしか返しません。その場合、書き込み中かどうかはほぼサイズだけで見分けます。`recv` のジョブでは、`stable_duration` に余裕を持たせてください。

## サイズの上限

`max_file_size_mb` より大きいファイルは、`size_limit` という理由でスキップします。最初の1回は警告として記録し、その後はファイルが変わるまで debug レベルで記録します。

## 同じ名前のファイルがあるとき

| `on_exists` | 転送先に同じ名前のファイルがあるときの動作 |
|---|---|
| `skip` | 送らない（`already_exists`）。`post_action` も行わないので、転送元は残る |
| `overwrite` | 2つのファイルを `verify` の方法で比べる。同じなら送り直さない（`identical`）が、`post_action` は行う。違えば置き換える |
| `update` | サイズか更新日時が転送元と違えば置き換える。[転送先を同じ状態に保つ](sync-ja.md)を参照 |

`overwrite` で何を同じとみなすかは、`verify` で決まります。`hash` なら内容が同じとき、`length` ならサイズが同じだけのときも含みます。`none` では比べないので、必ず送り直します。

`skip` では、転送元に残ったファイルを周期のたびに調べます。ためておくつもりがなければ、`post_action` を使ってください。また、送った後で書き換えたファイルも送り直しません。書き換えることのあるファイルには、`overwrite` か `update` を使います。

転送先にないディレクトリは作ります。`remote.path` 自体も同じです。

## 送信と検証

1. **書き込みます。** 本来の名前と同じ場所に `<name>.goft.tmp` として書きます。`verify: hash` なら、送りながらハッシュを計算します。
2. **転送元を確かめます。** 読んだバイト数が、書き終わったとみなしたときのサイズと同じで、サイズと更新日時が読む直前から変わっていないことを確かめます。違っていれば、まだ書き込み中だったということです。コピーを捨て、そのファイルを失敗にします。FTP サーバーが日時を返さないときは、サイズだけで判断します。
3. **検証します。** `hash` は転送先から読み戻してハッシュを比べ、`length` はサイズを比べます。`none` は何もしません。
4. **更新日時を設定します。** `on_exists: update` のときだけです。
5. **本来の名前に変えます。** `on_exists: skip` では、その間に同じ名前のファイルができていれば、それには手を付けず、コピーを捨てます。それ以外で、既存のファイルに重ねて名前を変えられないサーバーでは、先に古いファイルを削除します。その前に、新しいファイルを別の一時的な名前に変えてみます。名前の変更をまったく許可しないサーバーなら、古いファイルはそのまま残ります。

転送中の転送先は、次のように見えます。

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

ハッシュは XXH64 です。転送中の破損は見つけられますが、意図的な改ざんを防ぐものではありません。

`verify: hash` では、送るときと読み戻すときの2回、ファイルがネットワークを通ります。それが負担になるなら、軽い `length` が使えます。

## 転送した後

| `post_action` | 転送元のファイル |
|---|---|
| `none` | そのまま残す |
| `delete` | 削除する |
| `move` | `local.path` からの相対パスを保って `move_to` の下に移動する。`send` のみ |

`delete` と `move` は、ファイルが届いて検証に通った後で行います。その直前に転送元をもう一度調べ、送った後に変わっていれば、そのファイルには手を付けずに失敗とします。まだ送っていない内容を失うことはありません。

`move_to` に同じ名前のファイルがあれば移動は失敗し、転送元は残ります。goft が別の名前を付けることはありません。

`move_to` は別のディスクにあっても構いません。その場合も、同じディスクの中と同じように、更新日時と、Linux と macOS ではアクセス権を保ちます。

### 空になったディレクトリ

`remove_empty_dirs` を有効にすると、この周期で最後のファイルがなくなったサブディレクトリを削除します。それで親も空になれば、親も削除します。`local.path` 自体（`recv` のジョブでは `remote.path`）と、もともと空だったディレクトリ、新しいファイルが入ったディレクトリは削除しません。

```jsonl
{"time":"2026-12-22T06:01:18.059920159+09:00","level":"INFO","msg":"removed empty directory","job":"invoice-archive","direction":"send","cycle_id":"01MAD6H7C305X6GDSVZZSHYE4W","event":"postaction","src":"/data/out/invoice/2026-08/day-01"}
{"time":"2026-12-22T06:01:18.059932135+09:00","level":"INFO","msg":"removed empty directory","job":"invoice-archive","direction":"send","cycle_id":"01MAD6H7C305X6GDSVZZSHYE4W","event":"postaction","src":"/data/out/invoice/2026-08"}
{"time":"2026-12-22T06:01:18.060152825+09:00","level":"INFO","msg":"cycle complete","job":"invoice-archive","direction":"send","cycle_id":"01MAD6H7C305X6GDSVZZSHYE4W","event":"summary","files":2,"succeeded":2,"skipped":0,"failed":0,"bytes":34,"duration_ms":1000,"dirs_removed":2}
```

ディレクトリを削除できないときは警告を出しますが、失敗にはしません。

## 失敗と再試行

失敗したファイルは、同じ周期の中で、最初の1回を含めて `retry.max_attempts` 回まで試します。2回目までの待ち時間は `retry.interval` で、その後は毎回 `retry.backoff` 倍になります。既定では 2 秒、4 秒です。試行のたびに接続を開き直し、一時ファイルも別の名前（`<name>.2.goft.tmp`、`<name>.3.goft.tmp`）にします。

```jsonl
{"time":"2026-12-22T06:00:55.52830773+09:00","level":"WARN","msg":"retrying transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GFDCNY8NB4566J1YHH2Y","event":"transfer","src":"/data/out/invoice/invoice_202608_05.csv","attempt":2,"of":3,"retry_in_ms":1000,"error":"sftp: \"rename /upload/invoice/invoice_202608_05.csv.goft.tmp /upload/invoice/invoice_202608_05.csv: file exists\" (SSH_FX_FAILURE) (could not clear the destination first: remove /upload/invoice/invoice_202608_05.csv: sftp: \"remove /upload/invoice/invoice_202608_05.csv: directory not empty\" (SSH_FX_FAILURE))"}
{"time":"2026-12-22T06:00:56.531472163+09:00","level":"WARN","msg":"retrying transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GFDCNY8NB4566J1YHH2Y","event":"transfer","src":"/data/out/invoice/invoice_202608_05.csv","attempt":3,"of":3,"retry_in_ms":2000,"error":"sftp: \"rename /upload/invoice/invoice_202608_05.csv.2.goft.tmp /upload/invoice/invoice_202608_05.csv: file exists\" (SSH_FX_FAILURE) (could not clear the destination first: remove /upload/invoice/invoice_202608_05.csv: sftp: \"remove /upload/invoice/invoice_202608_05.csv: directory not empty\" (SSH_FX_FAILURE))"}
{"time":"2026-12-22T06:00:58.535669184+09:00","level":"ERROR","msg":"transfer","job":"invoice-upload","direction":"send","cycle_id":"01MAD6GFDCNY8NB4566J1YHH2Y","event":"transfer","src":"/data/out/invoice/invoice_202608_05.csv","dst":"sftp://invoice-sftp/upload/invoice/invoice_202608_05.csv","protocol":"sftp","bytes":17,"duration_ms":1,"verify":"hash","result":"failed","error":"sftp: \"rename /upload/invoice/invoice_202608_05.csv.3.goft.tmp /upload/invoice/invoice_202608_05.csv: file exists\" (SSH_FX_FAILURE) (could not clear the destination first: remove /upload/invoice/invoice_202608_05.csv: sftp: \"remove /upload/invoice/invoice_202608_05.csv: directory not empty\" (SSH_FX_FAILURE))","hash_src":"b2d06a1f4fa13583","hash_dst":"b2d06a1f4fa13583","attempt":3}
```

もう一度試しても結果が変わらない失敗は、同じ周期では再試行しません。

- ファイルがない、権限がない、名前がすでに使われている、使えない名前である
- FTP サーバーが 5xx を返した
- 転送中に転送元のファイルが変わった。次の周期で、変わらなくなるのをもう一度待ちます

`post_action` だけが失敗したときは、`post_action` だけをやり直します。ファイルは送り直しません。

1つのファイルが失敗しても、ほかのファイルは転送します。失敗したファイルは転送元に残っているので、次の周期でもう一度試します。

失敗した後、goft は一時ファイルを削除します。接続が切れていれば、次の接続で削除します。goft が強制終了したときは残りますが、後の試行が上書きします。

## 転送先で使えない名前

**大文字と小文字。** `A.csv` と `a.csv` を同じ名前とみなす転送先に、転送元の両方を送ろうとすると、どちらも送らずに両方を失敗にします。送れば、片方しか残らないためです。goft がどの転送先をそうみなすかは、[大文字と小文字](connections-ja.md#大文字と小文字)にあります。

**Windows。** Windows は、一部の名前を何も言わずに別のものとして保存します。`2026:01.csv` は `2026` というファイルの隠れたストリームに入り、`report.csv.` は末尾のドットがなくなります。Windows のディスクに書くとき、goft はこうした名前を書き込む前に拒否します。対象は、`: * ? " < > | \` か制御文字を含む名前、ドットか空白で終わる名前、`CON` や `NUL` などの予約名です。そのファイルは理由とともに失敗となり、残りは転送します。ネットワーク越しの Windows サーバーに対しては、この検査はしません。

## 新しいファイルのアクセス権

goft はアクセス権と所有者をコピーしません。

- Linux と macOS のローカルのディレクトリでは、ファイルを 0644、ディレクトリを 0755 で作ります（umask の分を除きます）。
- サーバーでは、サーバーが決めます。
- Windows では、新しいファイルはディレクトリのアクセス許可を継承します。

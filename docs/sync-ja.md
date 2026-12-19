# コピーを同期させ続ける

goft のジョブは普通、ファイルを届けるためのものです。1つのファイルを1度送り、検証し、たいていは
送り側で移動か削除をします。2つの設定を加えると、ジョブはこれとは違って、`rsync --times --delete`
のようにコピーを保つようになります。受け側には送り側にあるものが過不足なく揃い、各周期は前回から
変わったものだけを送ります。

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
    on_exists: update          # 新しいもの・変わったものを、サイズと更新日時で判断して送る
    delete_extraneous: true    # 送り側にもうないものを削除する
    max_delete: 100            # ただし1周期で100ファイルを超えては削除しない
```

何を送るかを決めるのが `on_exists: update`、何を削除するかを決めるのが `delete_extraneous` です。
どちらか一方だけでも使えます。どちらも向きを問いません。`recv` ジョブなら、同じやり方でローカルの
ディレクトリをサーバーに合わせ続けます。

rsync と同じく一方向です。受け側で変更されたファイルが送り側へコピーし返されることはありません。
次の周期で、送り側と食い違って見えればそのファイルを置き換え、送り側になければ削除します。

## 何をもって「変わった」とするか

`on_exists: update` は、送り側の各ファイルを受け側の同名ファイルと、サイズと更新日時で比べます。
rsync の quick check と同じ方法です。受け側にその名前のファイルがないとき、サイズが違うとき、
更新日時が送り側と違うときに送ります。判断のためにどちらのファイルも読むことはありません。

送ったコピーには、送り側の更新日時を付けます。付けるのは検証が済んだ後、本来の名前に rename する
前なので、本来の名前で置かれたファイルが日時を欠くことはありません。次の周期がそのファイルを
「変更なし」と判断できるのはこのためです。サイズと日時が送り側と一致するコピーはそのまま残します。

日時は秒単位で比べます。SFTP と FTP は整数の秒しか運ばないので、送り側の `09:30:00.6` は向こうでは
`09:30:00` になります。それより細かく比べると、そうしたコピーはすべて毎周期「変わった」ことに
なってしまいます。

この quick check は、rsync の既定と同じくサイズと日時を信用します。受け側のファイルが goft の
知らないところで同じサイズに書き換えられ、日時も元に戻されたなら、それには気づきません。
`on_exists: overwrite` は、同名のファイルがあれば両側を読みます（`verify: hash` なら両方を全部
読みます）。毎周期すべてのファイルを読む負担よりも、そちらが大事なジョブに向いています。

送ったファイルは、ほかの転送と同じく `verify` で検証します。

## 何を削除するか

`delete_extraneous` を有効にすると、各周期で受け側も一覧し、送り側にないファイルとディレクトリを
すべて削除します。受け側はジョブ自身の選び方、つまり `include`・`exclude`・`recursive` を通して見る
ので、ジョブが削除するのは、自分が送ったはずのものだけです。

- **ジョブが選ばない名前は削除しません。** `include: ["*.csv"]` なら、受け側の `README.txt` は
  このジョブが削除するものではありません。`exclude` が刈り込むディレクトリ（既定の `.*` に当たる
  `.snapshot` など）は、中を見ることもしません。
- **goft 自身の一時ファイルは削除しません。** どの選び方にも入らないからです。
- **`recursive` がなければ、最上位だけを見ます。** 受け側のサブディレクトリは、送り側と同じく
  そのままにします。
- **送り側にあってまだ送っていないファイルは、そのコピーを残します。** 書き込みが落ち着くのを
  待っているファイルや、`max_file_size_mb` を超えるファイルのことです。送っていないことと、
  なくなったことは違います。
- **ディレクトリは、中に何も残らないときだけ削除します。** 先にファイルを削除し、それから
  ディレクトリを深いものから順に削除します。ジョブが選ばないものがまだ入っているディレクトリや、
  その間に誰かが書き込んだディレクトリは残します。それを確かめるために一覧を取ります。
- **受け側のルートは削除しません。** まだ存在しない受け側には、削除するものがありません。

削除は転送の後に行います。新しいファイルが揃うまで、受け側は古いファイルを持ったままです。

削除したファイルは、ログには `delete` として、画面には `[-]` として記録します。削除が失敗したときは
転送と同じように再試行します。接続が切れたのならもう一度試す価値がありますが、権限のエラーには
ありません。それでも失敗したものはエラーとして記録し、そのディレクトリは残します。
`--run-once` での実行は終了コード 1 で終わります。

ある名前が片側ではファイル、もう片側ではディレクトリという場合は、2周期で解消します。最初の周期で
邪魔なものを削除し、次の周期で本来のものを送ります。

### `max_delete`

送り側が空に見えるとき（ディスクのマウントに失敗した、共有が空のまま上がってきた、`include` を
書き間違えた、など）、受け側のものはすべて削除されてしまいます。`max_delete` はこれに上限を設けます。
ある周期で削除すべきファイルが上限を超えたら、1つも削除せずにエラーを記録し、`--run-once` での
実行は終了コード 1 で終わります。転送はいつもどおり行います。

```
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  （0 件、0 B）
削除対象が 3 件あり max_delete 2 を超えるため、1 件も削除しませんでした
3 件は変更なし
```

```jsonl
{"time":"2026-12-19T21:09:05.627892863+09:00","level":"ERROR","msg":"too many files to delete, so none was deleted","job":"invoice-mirror","direction":"send","cycle_id":"01MA7399BGJDT2FMBJPGAFGPBS","event":"delete","files":3,"max_delete":2}
```

数えるのはファイルだけです。ディレクトリはファイルに伴って決まります。既定の 0 は上限なしで、
その場合 goft は起動時に警告します。普段の周期で削除する数より大きく、受け側が持つ数よりずっと
小さい値を選んでください。

監視を続けるジョブは、これを1度だけ知らせます。削除すべきファイルの数が同じままなら、以降の周期は
これを debug レベルで記録し、画面には何も出しません。数が変われば、あらためて知らせます。送り側が
元に戻るか、`max_delete` を引き上げれば、削除が行われます。

## 最初に実行する前に

`on_exists: update` の `send` ジョブでは、`goft test` が、受け側が goft の付けた日時を保つかを確かめます
（`recv` ジョブはこのマシン上で日時を付けるので、常に付けられます）。
空のファイルを書き、日時を付け、日時を読み戻し、ファイルを削除します。

```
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

日時を付けられないサーバーや、違う日時を返すサーバーは、最初の転送ではなくここで失敗します。

このようなジョブの `--dry-run` は受け側も読むので、送るものと削除するものを示し、何にも触れません。

```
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

この例では、`invoice_202608_01.csv` は前回コピーした後に修正され、`invoice_202608_03.csv` は新しく、
`invoice_202608_02.csv` は前のままです。受け側には、送り側にはもうない 7 月のファイルが 2 つ
残っています。

## 実行

```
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

ログには、転送はいつもどおり、削除は削除したパスとともに記録し、件数はサマリーに記録します。

```jsonl
{"time":"2026-12-19T21:09:03.617718615+09:00","level":"INFO","msg":"transfer","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"transfer","src":"/data/out/invoice/2026-08/invoice_202608_03.csv","dst":"sftp://backup-sftp/backup/invoice/2026-08/invoice_202608_03.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"70786bf69f817730","hash_dst":"70786bf69f817730"}
{"time":"2026-12-19T21:09:03.61819099+09:00","level":"INFO","msg":"transfer","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"transfer","src":"/data/out/invoice/invoice_202608_01.csv","dst":"sftp://backup-sftp/backup/invoice/invoice_202608_01.csv","protocol":"sftp","bytes":17,"duration_ms":0,"verify":"hash","result":"success","hash_src":"ca91bcad3bf3aa97","hash_dst":"ca91bcad3bf3aa97"}
{"time":"2026-12-19T21:09:03.618275495+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"delete","dst":"sftp://backup-sftp/backup/invoice/2026-07/invoice_202607_30.csv","bytes":17,"result":"success"}
{"time":"2026-12-19T21:09:03.61832851+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"delete","dst":"sftp://backup-sftp/backup/invoice/invoice_202607_31.csv","bytes":17,"result":"success"}
{"time":"2026-12-19T21:09:03.618487609+09:00","level":"INFO","msg":"delete","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"delete","dst":"sftp://backup-sftp/backup/invoice/2026-07","dir":true,"result":"success"}
{"time":"2026-12-19T21:09:03.61849876+09:00","level":"INFO","msg":"cycle complete","job":"invoice-mirror","direction":"send","cycle_id":"01MA7397CNKKYKESG7CMQ8KQFE","event":"summary","files":2,"succeeded":2,"skipped":0,"failed":0,"bytes":34,"duration_ms":1004,"unchanged":1,"deleted":2,"deleted_dirs":1}
```

ディレクトリのレコードには、`bytes` の代わりに `"dir":true` が付きます。失敗した削除は error
レベルで、`"result":"failed"` とその `error` を付けて記録します。サマリーには、`on_exists: update`
のジョブなら `unchanged` が、`delete_extraneous` のジョブなら `deleted` と `deleted_dirs` が付きます。
`delete_failed` と `delete_refused` は、削除できなかったものや `max_delete` で止めたものがあるとき
だけ付きます。

変更なしと判断したファイルは、`"result":"skipped"` と `"reason":"unchanged"` で debug レベルに
記録します。info レベルのログが、毎周期すべてのファイルで埋まらないようにするためです。

## することがないとき

このようなジョブの周期の大半は、変わったものも削除するものも見つけません。そうした周期は、ログには
debug レベルより上のものを何も書かず、監視を続けるジョブなら画面にも何も出しません。`--run-once`
での実行は、どのジョブだったかと、最新だったファイルの数を示します。

```
goft invoice-mirror  /data/out/invoice -> sftp://backup-sftp/backup/invoice  （0 件、0 B）
3 件は変更なし
```

判断にかかるのは一覧だけです。送り側の一覧はどのジョブとも同じで、受け側は送り先になる
ディレクトリを、`delete_extraneous` があれば全体を一覧します。ファイルは読みません。例外は、
日時を分単位でしか一覧しない FTP サーバーです（次の節を参照）。

## プロトコル

- **sftp**・**smb**・**local** は日時を秒単位で一覧し、それぞれのプロトコルの要求で日時を付けます。
- **ftp** と **ftps** が正確な日時を一覧するのは `MLSD` があるときだけです。これを持たない
  サーバー（vsftpd など）は日時を分単位で（古いファイルなら日単位で）一覧するので、goft は代わりに
  `MDTM` で日時を尋ねます。毎周期、ファイルごとに1回の要求です。`send` ジョブはサイズがコピーと
  一致するファイルについて、`recv` ジョブはすべてのファイルについて尋ねます。コピーに付けるのが
  送り側の日時そのものだからです。日時を付けるには `MFMT` か、日時を与える `MDTM` が必要で、
  vsftpd は `mdtm_write=NO` でない限りこれを受け付けます。どちらも持たないサーバーはコピーの日時を
  保てないので、そこへ送るファイルはすべて失敗します。`goft test` がその前に失敗を知らせます。
- `recv` ジョブはこのマシン上で日時を付けるので、常に付けられます。

## 制限

- **`post_action` は `none` でなければなりません。** 送り側のファイルを削除・移動するジョブでは
  比べる相手が残らず、`delete_extraneous` は送った直後のコピーを削除してしまいます。そのため、
  どちらの設定もそうした組み合わせを受け付けません。
- **削除するジョブの書き込み先には、ほかのジョブが書き込めません。** 有効な2つのジョブの書き込み先の
  一方がもう一方を含み、どちらかが `delete_extraneous` を持つなら、その設定は受け付けません。互いに
  相手の書き込んだものを削除してしまうからです。
- `delete_extraneous` のない `max_delete` や、負の `max_delete` は設定の誤りです。
- 大文字と小文字を区別しない受け側（Windows や macOS のディスク、SMB 共有、
  `remote.case_insensitive: true` としたサーバー）では、名前を大文字と小文字を無視して突き合わせます。
  送り側の `Invoice.csv` があれば、受け側の `invoice.csv` は削除せずに残します。

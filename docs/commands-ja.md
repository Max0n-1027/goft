# コマンドと出力

[English](commands.md) · [ドキュメント](README-ja.md)

## コマンド

| コマンド | 動作 |
|---|---|
| `goft` | 有効なジョブをすべて、止めるまで動かす。[サービスとして動かす](service-ja.md)を参照 |
| `goft --run-once NAME` | 1つのジョブを1周期だけ実行して終了する。繰り返し指定すると、その順に実行する |
| `goft --dry-run` | 転送・削除する対象を一覧にするだけで、実際には何もしない。対象は `--run-once` で指定したジョブで、指定がなければ有効なジョブすべて |
| `goft jobs [NAME...]` | 設定を検査し、ジョブの一覧を出す。ジョブを指定すると、その設定を出す |
| `goft test [NAME...]` | 設定を検査し、指定したジョブと同じ方法で接続する。指定がなければ有効なジョブすべて |
| `goft schema` | 設定の JSON Schema を出力する |
| `goft completion SHELL` | `bash`・`zsh`・`fish`・`powershell` 用の補完スクリプトを出力する。読み込み方は `goft completion SHELL --help` で分かる |
| `goft version` | バージョン、コミット、ビルド日時を表示する |
| `goft help [COMMAND]` | `--help` と同じくヘルプを表示する |

| フラグ | 意味 |
|---|---|
| `-c`, `--config PATH` | 設定ファイル。省略したときは[決まった順に探す](configuration-ja.md#設定ファイルの場所) |
| `--log-level LEVEL` | 設定にあるすべての `log.level` の代わりに、このレベルを使う |
| `--console`, `--no-console` | 画面表示を有効・無効にする |
| `--lang en\|ja` | 表示する言語 |
| `--run-once NAME`, `--dry-run` | 上の表のとおり。この2つは `goft` だけで、ほかのフラグはどのコマンドでも使える |

## 終了コード

| コード | 意味 |
|---|---|
| 0 | すべて成功した。することがなかった場合と、サービスを止めた場合も 0 |
| 1 | 最後まで実行したが、失敗したファイルがある。または、削除に失敗したか、`max_delete` によって削除をやめた |
| 2 | 実行を始められないか、終えられなかった。設定やコマンドラインの誤り、接続の失敗、別のプロセスが使用中のジョブやログファイル、中断など |

複数のジョブを実行したときは、最も悪い結果のコードになります。`goft test` は、設定どおりに使えないジョブが1つでもあれば 2 で終わります。

## 1回だけ実行する

`--run-once` では、`enabled: false` のジョブも実行できます。設定にない名前を指定すると、どのジョブも実行せずに終わります。複数のジョブを指定したときは、1つが失敗しても次のジョブを実行します。

goft は `stable_duration` の間を置いて転送元を2回調べ、その間に変わらなかったファイルを転送します。そのため、対象のファイルがあれば少なくともその時間がかかります。

```console
goft invoice-upload  /data/out/invoice -> sftp://invoice-sftp/upload/invoice  （4 件、3.4 MiB）
[2/4] archive.dat                                 2.0 MiB  スキップ    0.0s  サイズ上限を超過
[1/4] 2026-08/invoice_202608_03.csv                  17 B  完了        0.0s
[4/4] invoice_202608_02.csv                     625.0 KiB  完了        0.0s
[3/4] invoice_202608_01.csv                     830.1 KiB  完了        0.0s
4 件: 転送 3（1.4 MiB）、スキップ 1、失敗 0  3.0 秒
```

各行には、一覧の中での番号、名前、サイズ、結果、かかった時間と、スキップや失敗の理由が出ます。ワーカーが複数あるときは、終わった順に並びます。`recv` のジョブでは矢印が `<-` になります。

もう一度実行すると、すべて転送先にあります。

```console
goft invoice-upload  /data/out/invoice -> sftp://invoice-sftp/upload/invoice  （4 件、3.4 MiB）
[2/4] archive.dat                                 2.0 MiB  スキップ    0.0s  サイズ上限を超過
[1/4] 2026-08/invoice_202608_03.csv                  17 B  スキップ    0.0s  転送先に既にある
[4/4] invoice_202608_02.csv                     625.0 KiB  スキップ    0.0s  転送先に既にある
[3/4] invoice_202608_01.csv                     830.1 KiB  スキップ    0.0s  転送先に既にある
4 件: 転送 0（0 B）、スキップ 4、失敗 0  3.0 秒
```

ファイルが1つも見つからなければ、何も表示せずに終了コード 0 で終わります。

Ctrl+C を押すと、転送中のファイルを最後まで送り、新しいファイルは始めません。

```console
goft statement-upload  /data/out/statement -> /backup/statement  （3 件、6.0 MiB）
[1/3] part-1.dat                                  2.0 MiB  完了        1.9s
3 件: 転送 1（2.0 MiB）、スキップ 0、失敗 0、未着手 2  2.9 秒で中断
goft: ジョブ "statement-upload": 実行が終わる前に中断されました
```

## 実行する前に確かめる: `--dry-run`

```console
goft invoice-upload  /data/out/invoice -> sftp://invoice-sftp/upload/invoice  （ドライラン）
  2026-08/invoice_202608_03.csv                  17 B
  archive.dat                                 2.0 MiB
  invoice_202608_01.csv                     830.1 KiB
  invoice_202608_02.csv                     625.0 KiB
4 件、3.4 MiB を転送する予定です（何も送っていません）
```

ドライランは転送元を調べ、書き込みが落ち着くのを待って、そこで終わります。そのため、次の2点に注意してください。

- 転送先に何があるかは分かりません。`on_exists: skip` や `max_file_size_mb` でスキップするはずのファイルも一覧に出ます。例外は `on_exists: update` か `delete_extraneous` のあるジョブです。[転送先も調べる](sync-ja.md#最初に実行する前に)ので、変更のないファイルを除き、削除するファイルも表示します。
- 普通の実行と同じく、ジョブのログに書き、[ロック](service-ja.md#ロック)を取ります。サービスがそのジョブを動かしているときや、ほかのジョブのために同じログファイルに書いているときは、ドライランも拒否されます。

## ジョブを確認する: `goft test`

```console
設定          /etc/goft/goft.yaml                                OK

ジョブ        invoice-upload                                     send
ローカル      /data/out/invoice                                  OK  読み書き可能
解決          host = invoice-sftp                                (yaml)
解決          port = 22                                          (yaml)
解決          user = uploader                                    (yaml)
解決          password = REDACTED                                (yaml)
解決          private_key = /home/svc-transfer/.ssh/id_ed25519   (default)
解決          known_hosts = /home/svc-transfer/.ssh/known_hosts  (yaml)
接続          sftp://invoice-sftp:22/upload/invoice              OK
送信（書込）  書き込み可能                                       OK
```

| 行 | 確認した内容 |
|---|---|
| `設定` | 設定ファイルを読めて、内容が正しい |
| `ジョブ` | 以下の行がどのジョブのものか |
| `警告` | ジョブは動くが、見直したほうがよい点 |
| `ローカル` | ローカルのディレクトリを読める。ジョブに必要なら書き込みもできる |
| `解決` | 接続の設定と、その出どころ。出どころは `yaml`・`ssh_config`・`netrc`・`credential_manager`・`env`・`default` のどれか。パスワードは表示しない |
| `接続`（`protocol: local` では `リモート`） | 認証まで済ませて接続できた |
| `送信（書込）` | `send` のジョブが転送先に書き込める |
| `送信（更新日時）` | `on_exists: update` で、転送先が設定した更新日時を保つ |
| `受信（一覧）` | `recv` のジョブが転送元を一覧できる |
| `受信（削除）` | `post_action: delete` の `recv` のジョブが、削除に必要な、転送元への書き込みができる |

書き込みは、`.goft-test-<pid>` というディレクトリを作ってすぐ削除する方法で確かめます。`送信（更新日時）` では空のファイルを使います。転送先がまだなくても失敗にはしません。最初の転送のときに作るので、ここでは、実在する一番近い上位のディレクトリを確かめます。

`goft test` はロックを取らず、ログにも書かないので、サービスの稼働中にも使えます。

## ジョブを一覧する: `goft jobs`

```console
名前             方向  状態  間隔・予定   次の実行          転送元 -> 転送先
invoice-upload   send  有効  5s           -                 /data/out/invoice -> sftp://invoice-sftp/upload/invoice
report-download  recv  有効  1m0s         -                 ftp://report-ftp/outgoing -> /data/in/report
report-upload    send  有効  0 2 * * 1-5  2026-12-28 02:00  /data/out/report -> sftp://report-sftp/upload/report
invoice-archive  send  無効  5s           -                 /data/done/invoice -> /backup/invoice
```

サービスは、ジョブを `poll_interval` ごとか、[`schedule`](schedule-ja.md) の時刻に動かします。`次の実行` は後者の場合だけ表示します。

### ジョブの設定を表示する: `goft jobs NAME`

ジョブを1つ以上指定すると、そのジョブが実際に使う設定を表示します。無効なジョブも表示できます。次は `goft jobs report-upload` の出力です。

```console
jobs:
  # /etc/goft/goft.yaml
  # 次の実行: 2026-12-28 02:00
  - name: report-upload
    direction: send
    enabled: true                          # 既定値
    local:
      path: /data/out/report
    remote:
      protocol: sftp
      host: report-sftp
      path: /upload/report
      user: report
      password: REDACTED
      use_ssh_agent: true                  # 既定値
      insecure_skip_host_key_check: false  # 既定値
      use_ssh_config: true                 # 既定値
      connect_timeout: 30s                 # 既定値
      io_timeout: 5m0s                     # 既定値
      bandwidth_limit_mibs: 0              # 既定値
    recursive: false                       # 既定値
    include: ['*']                         # 既定値
    exclude: ['*.tmp', '*.part', .*]       # 既定値
    max_file_size_mb: 0                    # 既定値
    schedule: 0 2 * * 1-5
    stable_duration: 3s                    # 既定値
    workers: 1                             # 既定値
    verify: hash                           # 既定値
    on_exists: skip                        # 既定値
    post_action: none                      # 既定値
    remove_empty_dirs: false               # 既定値
    delete_extraneous: false               # 既定値
    max_delete: 0                          # 既定値
    retry:
      max_attempts: 3                      # 既定値
      interval: 2s                         # 既定値
      backoff: 2                           # 既定値
    log:
      level: info                          # 既定値
      rotation: size                       # 既定値
      max_size_mb: 100                     # 既定値
      max_backups: 7                       # 既定値
      max_age_days: 30                     # 既定値
      compress: true                       # 既定値
```

- `jobs:` のすぐ下は、そのジョブを書いたファイルです。`schedule` のある有効なジョブでは、その下に次の実行時刻が出ます。
- `# 既定値` は、ファイルに書かれていない設定です。`# --log-level` は、コマンドラインで指定したレベルです。
- `${NAME}` は値に置き換えて、パスは絶対パスにして表示します。
- パスワードとパスフレーズは `REDACTED` と表示します。それ以外は、そのまま設定ファイルに写せます。
- 書かれておらず、決まった既定値もない設定は表示しません（`move_to` など）。`~/.ssh/config` など、接続するときに調べる値も表示しません。こちらは [`goft test`](#ジョブを確認する-goft-test) で確かめられます。

## 画面表示

画面表示は、見ている人のためのものです。記録として残すのは[ログ](logging-ja.md)です。

| | 画面表示 |
|---|---|
| `--run-once` | あり。`--no-console` で消せる |
| `--dry-run` | 常にあり |
| サービスとしての `goft` | なし。`--console` で表示する |

`--console` を付けたサービスは、周期が終わってから、その周期の分をまとめて表示します。表示するのは、転送か削除をしたときと、問題が起きたときだけです。何も出なければ、することがなかったということです。

どこまで表示するかは `log.level` で決まります。

| レベル | 画面表示 |
|---|---|
| `error` | 失敗とまとめ |
| `warn` | さらに、`max_file_size_mb` を超えたファイル |
| `info` | さらに、そのほかのファイルを1行ずつ |
| `debug` | さらに、同じ行に転送先のハッシュと転送速度 |

結果に色が付くのは端末に出すときだけです。ジョブに `log.path` がなければ、画面表示が有効な間、ログは標準エラー出力に出ます。このため、2つを分けられます。

```bash
goft --run-once invoice-upload 2>/dev/null    # 画面表示だけ
```

```bash
goft --run-once invoice-upload >/dev/null     # ログだけ
```

どちらも UTF-8 で書きます。Windows のコンソールが地域のコードページのままだと、ASCII 以外の名前が文字化けします。`chcp 65001` を実行するか Windows Terminal を使えば、正しく表示されます。

## 言語

画面表示、`goft test`、ヘルプ、エラーメッセージは、英語か日本語で表示します。次のうち、最初に設定されているもので決まります。

1. `--lang en` か `--lang ja`
2. 環境変数 `GOFT_LANG`（`en` か `ja`）
3. ロケール（`LANGUAGE`、`LC_ALL`、`LC_MESSAGES`、`LANG`）
4. Windows では、アカウントの表示言語

それが日本語なら日本語、そうでなければ英語になります。`--lang` と `GOFT_LANG` にほかの値を指定するとエラーです。ログは常に英語です。誰がジョブを起動しても、同じ言葉で検索できます。

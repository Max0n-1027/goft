# 設定

[English](configuration.md) · [ドキュメント](README-ja.md)

goft は1つの YAML ファイルと、そこに書かれたジョブファイルを読みます。このページには全設定を載せています。使用例は [goft.example.yaml](../goft.example.yaml) を参照してください。

## 設定ファイルの場所

`--config`（`-c`）でファイルを指定します。指定しなければ、次の順に探して最初に見つかったものを使います。

1. カレントディレクトリの `goft.yaml`
2. ユーザーの設定ディレクトリの `goft/goft.yaml`。設定ディレクトリは、Linux では `~/.config`（`$XDG_CONFIG_HOME` があればそこ）、macOS では `~/Library/Application Support`、Windows では `%AppData%` です
3. `/etc/goft/goft.yaml`。Windows では `%ProgramData%\goft\goft.yaml`

設定を読むのは起動時の1回だけです。変更を反映するには、サービスを再起動します。

## ファイルの構成

```yaml
# /etc/goft/goft.yaml
service:                        # プロセス全体の設定
  log:
    path: /var/log/goft/goft.log

job_files:                      # ほかのファイルに書いたジョブ
  - jobs.d/*.yaml

jobs:                           # ジョブ
  - name: invoice-upload
    direction: send
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: invoice-sftp
      path: /upload/invoice
    post_action: move
    move_to: /data/done/invoice
```

ジョブファイルに書けるのは `jobs:` のリストだけです。

```yaml
# /etc/goft/jobs.d/report.yaml
jobs:
  - name: report-download
    direction: recv
    local:
      path: /data/in/report
    remote:
      protocol: ftp
      host: report-ftp
      path: /outgoing
    poll_interval: 1m
```

## 値の書き方

- **設定の名前は小文字で書きます。** goft にない設定は無視せず、エラーにします。
- **時間には単位が必要です。** `30s`、`5m`、`1h30m` のように書きます。使える単位は `ns`・`us`・`ms`・`s`・`m`・`h` です。単位を省けるのは `0` だけです。
- **数値や真偽値に見える文字列は引用符で囲みます。** 例: `password: "1234"`
- **項目が1つでもリストはリストで書きます。** 例: `include: ["*.csv"]`
- **セクションは空でも構いませんが、設定の値は空にできません。** `retry:` の下に何も書かなければ既定値になります。`port:` のように値がなければエラーです。
- **`${NAME}` は環境変数の値に置き換わります。** どのファイルのどの値でも使えます。設定されていない変数はエラーになり、空の値が設定された変数はそのまま使います。波括弧のない `$` は普通の文字です。コメントの中の変数は無視します。
- **相対パスは、それを書いたファイルのディレクトリを基準にします。** goft を起動したディレクトリではありません。`~` を展開するのは `private_key`・`known_hosts`・`ssh_agent` だけです。

## 設定の一覧

### 全体

| 設定 | 既定値 | 意味 |
|---|---|---|
| `service.log` | [ログ](#ログ)を参照 | サービス自身のログ。開始、停止、起動の失敗を記録する |
| `service.lock_dir` | [ロック](service-ja.md#ロック)を参照 | ロックファイルを置くディレクトリ。2つのプロセスが同じジョブを実行したり、同じログファイルに書いたりするのを防ぐ |
| `job_files` | なし | ファイル名、またはそのリスト。`*`・`?`・`[` を含むパターンは何にも一致しなくてもよいが、普通の名前のファイルは存在しなければならない。パターンとみなすのはここに書いた部分だけで、基準になるディレクトリの名前は含まない。重複して一致したファイルは1回だけ読む |
| `jobs` | なし | ジョブのリスト。ジョブファイルと合わせて1つ以上必要 |

### ジョブ

| 設定 | 既定値 | 意味 |
|---|---|---|
| `name` | **必須** | ログとコマンドラインで使うジョブの名前。大文字小文字の違いを無視して一意にする |
| `direction` | **必須** | `send`（ローカルからリモートへ）か `recv`（リモートからローカルへ） |
| `enabled` | `true` | `false` にするとサービスでは動かさない。`--run-once` では実行できる |
| `local.path` | **必須** | このマシンのディレクトリ。どちらの向きでも、存在していなければならない |
| `remote` | **必須** | 相手側。[リモート](#リモート)を参照 |

対象にするファイル（[詳細](transfer-ja.md#対象のファイルを選ぶ)）:

| 設定 | 既定値 | 意味 |
|---|---|---|
| `recursive` | `false` | サブディレクトリも対象にする |
| `include` | `["*"]` | ファイル名がこのパターンのどれかに一致すること |
| `exclude` | `["*.tmp", "*.part", ".*"]` | ファイル名がこのパターンのどれにも一致しないこと。一致したディレクトリは中身ごと除外する |
| `max_file_size_mb` | `0` | この大きさ（MiB）を超えるファイルはスキップする。0 は無制限 |
| `stable_duration` | `3s` | ファイルが変わらなくなってから対象にするまでの時間。0 にすると確認せず、警告を出す |
| `poll_interval` | `5s` | サービスの周期と周期の間隔 |
| `schedule` | なし | `poll_interval` ごとではなく、決まった時刻に動かす。`"0 2 * * 1-5"` のような cron 式で書く。[決まった時刻に動かす](schedule-ja.md)を参照 |
| `workers` | `1` | 同時に転送するファイルの数。それぞれが別の接続を使う |

ファイルの扱い（[詳細](transfer-ja.md)）:

| 設定 | 既定値 | 意味 |
|---|---|---|
| `verify` | `hash` | `hash` は読み戻して xxHash を比べる。`length` はサイズを比べる。`none` は検証しない |
| `on_exists` | `skip` | 同じ名前のファイルがあるときの動作。`skip`・`overwrite`・`update` |
| `post_action` | `none` | 転送後の転送元の扱い。`none`・`delete`・`move`（`send` のみ） |
| `move_to` | なし | `move` の移動先。`move` では必須で、`local.path` の外でなければならない |
| `remove_empty_dirs` | `false` | 転送によって空になった転送元のサブディレクトリを削除する。`post_action` が `delete` か `move` のときだけ使える |
| `delete_extraneous` | `false` | 転送元にないファイルを転送先から削除する。`post_action: none` のときだけ使える。[転送先を同じ状態に保つ](sync-ja.md)を参照 |
| `max_delete` | `0` | 1周期で削除するファイルがこの数を超えるときは、1つも削除しない。0 は無制限で、警告を出す |

失敗したときの再試行（[詳細](transfer-ja.md#失敗と再試行)）:

| 設定 | 既定値 | 意味 |
|---|---|---|
| `retry.max_attempts` | `3` | 1ファイルあたりの試行回数。最初の1回を含む。1 にすると再試行しない |
| `retry.interval` | `2s` | 2回目の試行までの待ち時間 |
| `retry.backoff` | `2.0` | 待ち時間を毎回何倍にするか。1 以上 |

### リモート

| 設定 | 既定値 | プロトコル | 意味 |
|---|---|---|---|
| `protocol` | **必須** | | `sftp`・`ftp`・`ftps`・`smb`・`local` |
| `host` | **必須** | `local` 以外 | ホスト名かアドレス。`sftp` では `~/.ssh/config` の `Host` の別名も使える |
| `port` | プロトコルによる | `local` 以外 | sftp は 22、ftp と ftps は 21、`implicit_tls` の ftps は 990、smb は 445 |
| `path` | **必須** | すべて | 相手側のディレクトリ。`smb` では共有からの相対パス |
| `user`, `password` | [資格情報](connections-ja.md#資格情報)を参照 | `local` 以外 | |
| `private_key` | [鍵](sftp-ja.md#鍵)を参照 | `sftp` | 認証に使う鍵ファイル。指定するとほかの鍵は使わない |
| `private_key_passphrase` | なし | `sftp` | 鍵のパスフレーズ。ssh-agent がその鍵を持っていれば不要 |
| `use_ssh_agent` | `true` | `sftp` | ssh-agent の鍵を使う |
| `ssh_agent` | [ssh-agent](sftp-ja.md#ssh-agent) を参照 | `sftp` | エージェントのソケット。Windows では名前付きパイプ |
| `known_hosts` | `~/.ssh/known_hosts` | `sftp` | サーバーのホスト鍵を照合するファイル |
| `insecure_skip_host_key_check` | `false` | `sftp` | どのホスト鍵も受け入れる。警告を出す |
| `use_ssh_config` | `true` | `sftp` | 書かなかった設定を `~/.ssh/config` から補う |
| `ssh_config_file` | なし | `sftp` | 既定のファイルの代わりに読むファイル |
| `use_netrc` | `true` | `ftp`・`ftps` | `user` と `password` を `~/.netrc` から補う |
| `netrc_file` | [netrc](connections-ja.md#netrc) を参照 | `ftp`・`ftps` | 既定のファイルの代わりに読むファイル |
| `implicit_tls` | `false` | `ftps` のみ | `AUTH TLS` で切り替えるのではなく、最初から TLS で通信する |
| `ca_file` | システムの CA | `ftps` のみ | システムの CA の代わりに信頼する証明書の PEM ファイル |
| `use_credential_manager` | `true` | `local` 以外 | Windows で、`user` と `password` を資格情報マネージャーから補う |
| `credential_target` | `goft:<protocol>://<host>` | `local` 以外 | 資格情報マネージャーのエントリの名前 |
| `share` | **必須** | `smb` | 共有の名前 |
| `domain` | なし | `smb` | ユーザーのドメインかワークグループ |
| `case_insensitive` | [大文字と小文字](connections-ja.md#大文字と小文字)を参照 | すべて | リモート側が `A.csv` と `a.csv` を同じ名前とみなすか |
| `connect_timeout` | `30s` | `local` 以外 | 認証まで含めて、接続を開くのにかけてよい時間 |
| `io_timeout` | `5m` | `local` 以外 | データがまったく流れない接続を切るまでの時間。0 にすると切らない |
| `bandwidth_limit_mibs` | `0` | すべて | ジョブ全体で1秒間に流すファイルデータの上限（MiB/s）。0 は無制限で、指定するなら 0.001 以上 |

「のみ」と書いた設定は、ほかのプロトコルで使うとエラーになります。`protocol: local` では `host`・`port`・`user`・`password`・`share` もエラーになります。

### ログ

`service.log` と各ジョブの `log` は、同じ設定を持ちます。詳しくは[ログ](logging-ja.md)で説明しています。

| 設定 | 既定値 | 意味 |
|---|---|---|
| `path` | なし | ログファイル。なければ標準出力に書く。画面表示が有効な間は標準エラー出力に書く。Windows サービスでは必須 |
| `level` | `info` | `debug`・`info`・`warn`（`warning` も可）・`error`。画面表示の詳しさも決める |
| `fields` | `rate_mibs` 以外すべて | ファイルごとのレコードに書く項目: `src`・`dst`・`protocol`・`bytes`・`duration_ms`・`verify`・`result`・`reason`・`error`・`hash_src`・`hash_dst`・`attempt`・`rate_mibs` |
| `rotation` | `size` | 新しいファイルに切り替える基準。`size`（大きさ）のほか、`daily`（毎日）・`monthly`（毎月）も選べる |
| `max_size_mb` | `100` | 切り替える大きさ（MiB）。0 は 100 と同じ |
| `max_backups` | `7` | 残す古いファイルの数。0 はすべて残す |
| `max_age_days` | `30` | 古いファイルを残す日数。0 は無期限 |
| `compress` | `true` | 古いファイルを gzip で圧縮する |

## 起動時の検査

設定を読むコマンドは、最初に設定全体を検査します。1つでも誤りがあれば、どのジョブも始めずに終了します。編集した設定をすばやく確かめるには `goft jobs` が便利です。[`goft jobs NAME`](commands-ja.md#ジョブの設定を表示する-goft-jobs-name) は、そのジョブが実際に使う設定を、既定値も含めて表示します。

**1. 各ファイルを [JSON Schema](../schema/goft.schema.json) で検査します。** 存在しない設定、型の違い、選択肢にない値、必須の設定の漏れを、行番号付きでまとめて報告します。たとえば、このファイルでは:

```yaml
# goft.yaml（5か所に誤りがあります）
jobs:
  - name: invoice-upload
    direction: send
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: invoice-sftp
      path: /upload/invoice
      port: "22"
    include: "*.csv"
    poll_interval: 5
    post_acton: move
    move_to: /data/done/invoice
    log:
      level: INFO
```

次のように報告します。

```console
goft: 設定 /etc/goft/goft.yaml に誤りがあります:
11 行目: ジョブ invoice-upload: remote.port は整数で書いてください（文字列になっています）
12 行目: ジョブ invoice-upload: include はリストで書いてください（文字列になっています）
13 行目: ジョブ invoice-upload: poll_interval は 30s、5m、1h30m のような時間で書いてください（5 になっています）
14 行目: ジョブ invoice-upload: post_acton という設定はありません（post_action の書き間違いではありませんか？）
17 行目: ジョブ invoice-upload: log.level "INFO" は無効です (debug | info | warn | warning | error)
```

**2. `${NAME}` を置き換えてから、ジョブを1つずつ検査します。**

- `local.path` が存在し、ディレクトリであること
- `include` と `exclude` のパターンが、正しい形で書かれていること。たとえば `[a` は、`]` がないので誤りです
- `schedule` が cron 式として正しく、該当する時刻があること
- `post_action: move` は `send` のジョブだけにあり、`move_to` が `local.path` の外にあること
- `remove_empty_dirs` は `post_action` が `delete` か `move` のときだけにあること
- `on_exists: update` と `delete_extraneous` は `post_action: none` のときだけ、`max_delete` は `delete_extraneous` があるときだけにあること
- `protocol: local` で、一方のディレクトリがもう一方の中にないこと

**3. ジョブ同士の関係を検査します。** 次のものはエラーになります。

- 同じ名前のジョブ（大文字小文字の違いは無視します）
- 有効な2つのジョブが、同じディレクトリ（または一方がもう一方の中にあるディレクトリ）からファイルを取り、どちらかが転送元を削除・移動する
- 有効な2つのジョブが、同じディレクトリ（または一方がもう一方の中にあるディレクトリ）に書き込み、どちらかに `delete_extraneous` がある
- `move_to` が、`delete_extraneous` のある有効な別のジョブの転送先の中にある。移動したファイルが削除されてしまいます
- ジョブが削除・移動するファイルの中に、ログファイルがある。別の場所に置くか、`exclude` で除外してください
- 有効なジョブがファイルを循環させる
- ジョブ同士、またはジョブとサービスが、ローテーションの設定を変えて同じログファイルを使う

サーバーは `host` に書いた名前で比べます。別名とアドレスが同じマシンを指していても、goft は気づきません。`smb` と、`case_insensitive: true` を設定した接続では、大文字と小文字だけが違うディレクトリを同じものとみなします。

**警告**では goft は止まりません。ジョブのログと `goft test` に出ます。対象は、`stable_duration: 0`、`insecure_skip_host_key_check`、`recursive` のない `remove_empty_dirs`、`max_delete` のない `delete_extraneous` です。

正しい形のパターンが意図どおりのものかどうかは、goft には分かりません。パターンが何を選ぶかは `--dry-run` で確かめられます。

## エディタで検証する

JSON Schema に対応したエディタなら、設定の名前を補完し、説明を表示し、誤りを書いたその場で示せます。使っている goft のスキーマを保存してください。

```bash
goft schema > goft.schema.json
```

同じものが、リリースのアーカイブとリポジトリに `schema/goft.schema.json` としてあります。メインのファイルにもジョブファイルにも使えます。

- **VS Code**（Red Hat の YAML 拡張機能）など、yaml-language-server を使うエディタでは、ファイルの1行目に次のように書きます。パスはそのファイルからの相対パスです。

  ```yaml
  # yaml-language-server: $schema=goft.schema.json
  ```

- **JetBrains の IDE** では、*Settings | Languages & Frameworks | Schemas and DTDs | JSON Schema Mappings* でファイルを追加し、バージョン 7 を選びます。

## バージョンアップ

サービスを再起動する前に、新しい goft で `goft -c goft.yaml jobs` を実行してください。直すべき箇所を報告します。

**v0.3 より前から。** 以前は1つのファイルが1つのジョブで、向きはコマンドで選んでいました。設定を `jobs:` の下に、`name` と `direction` を持つ1つの項目として移します。

| 以前 | 現在 |
|---|---|
| `goft send -c job.yaml`、`goft recv -c job.yaml` | `goft --run-once NAME`。向きはジョブの `direction` に書く |
| `goft serve send -c job.yaml` | `goft`。有効なジョブをすべて動かす |
| `--log-file` | ジョブの `log.path` |
| 相対パスは作業ディレクトリが基準 | 相対パスはファイルのディレクトリが基準 |

**v0.3 から。** 以前は無視したり変換したりしていた書き方を、JSON Schema がエラーにします。

| 書き方 | v0.3 | 現在 |
|---|---|---|
| goft にない設定（`post_acton`） | 無視 | エラー |
| 大文字（`Name:`、`level: INFO`） | 小文字として読む | エラー |
| 単位のない時間（`poll_interval: 5`） | 5 ナノ秒 | エラー |
| カンマ区切りの文字列（`include: "*.csv,*.txt"`） | リストに分割 | エラー。リストで書く |
| 引用符付きの数値や真偽値（`workers: "4"`） | 変換 | エラー。引用符を外す |
| 引用符のない文字列（`password: 1234`） | 変換 | エラー。引用符を付ける |
| 値のない設定（`port:`） | 書かなかったものとみなす | エラー。行を削除する |

**v0.4 から。** `goft service install` と `goft service uninstall` はなくなりました。Windows サービスは [`sc.exe` で登録](service-ja.md#windows)します。登録済みのサービスは、そのまま動きます。

**v0.5 から。** 以前は気づかないまま動いていた次の2つを、エラーにします。

- `include` と `exclude` の誤ったパターン。以前は何にも一致しませんでした。
- 別の goft プロセスが書いているログファイルを使う実行。以前は互いのレコードを壊していました。サービスや別の実行が同じファイルに書いている間に、手作業や cron で動かすジョブには、[専用の `log.path`](logging-ja.md#ファイルとローテーション) を設定してください。

**v0.5.3 から。** ファイルや記録が失われる次の設定を、エラーにします。

- ジョブが削除・移動するファイルの中に、ログファイルがある。
- `move_to` が、`delete_extraneous` のある有効な別のジョブの転送先の中にある。
- `smb` か `case_insensitive: true` の接続で、[共有できない](#起動時の検査)ジョブ同士が、大文字と小文字だけが違う同じディレクトリを使っている。
- ログファイルに書き込めない。以前は記録のないまま転送していました。`goft jobs` と `goft test` では調べません。ジョブやサービスが、開始するときに理由を表示して終了コード 2 で終わります。

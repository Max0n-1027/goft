# goft

[English](README.md)

goft は、ローカルのディレクトリと FTP・FTPS・SFTP・SMB サーバー（または同じマシンの別のディレクトリ）との間でファイルを転送し、転送したすべてのファイルを検証します。YAML の設定に書いたジョブを1つのプロセスですべて動かします。監視を続けるサービスとしても、コマンドラインから1回だけでも実行でき、ファイルごとの結果を JSON Lines で記録します。

```console
$ goft -c goft.yaml --run-once invoice-upload
goft invoice-upload  /data/out/invoice -> sftp://invoice-sftp/upload/invoice  （4 件、3.4 MiB）
[2/4] archive.dat                                 2.0 MiB  スキップ    0.0s  サイズ上限を超過
[1/4] 2026-08/invoice_202608_03.csv                  17 B  完了        0.0s
[4/4] invoice_202608_02.csv                     625.0 KiB  完了        0.0s
[3/4] invoice_202608_01.csv                     830.1 KiB  完了        0.0s
4 件: 転送 3（1.4 MiB）、スキップ 1、失敗 0  3.0 秒
```

## 1つのファイルに対して行うこと

1. **書き終わるまで待ちます。** サイズと更新日時が変わらなくなったファイルだけを対象にします。
2. **一時的な名前で書き込みます。** 転送先では、まず `<name>.goft.tmp` という名前で書きます。
3. **検証します。** 既定では転送先のファイルを読み戻し、送った内容と xxHash を比べます。
4. **本来の名前に変えます。** 途中で goft が強制終了しても、転送先に本来の名前で書きかけのファイルが現れることはありません。
5. **転送元を片付けます。** 設定に応じて、残す・削除する・移動するのどれかを行います。ここまでの手順が成功したときだけです。
6. **結果を記録します。** 送った・スキップした・失敗したのどれであっても、ログに残します。検証に使った両側のハッシュも記録します。

`rsync --times --delete` のように、転送先を転送元と[同じ状態に保つ](docs/sync-ja.md)こともできます。

## インストール

[リリースページ](https://github.com/Max0n-1027/goft/releases)から環境に合うアーカイブをダウンロードして展開し、実行ファイルを `PATH` の通った場所に置きます。依存するもののない単一の実行ファイルで、Linux・macOS・Windows の amd64 と arm64 に対応しています。

```bash
version=vX.Y.Z    # ダウンロードしたリリース
sha256sum -c SHA256SUMS --ignore-missing
tar xzf goft_${version}_linux_amd64.tar.gz
sudo install goft_${version}_linux_amd64/goft /usr/local/bin/
```

Go 1.25 以降があれば、ソースからもインストールできます。

```bash
go install github.com/Max0n-1027/goft@latest
```

## 使ってみる

`goft.yaml` にジョブを書きます。次の例は、ディレクトリにある CSV ファイルを SFTP サーバーに送ります。認証には `ssh` と同じ鍵を使います。

```yaml
jobs:
  - name: invoice-upload
    direction: send             # ローカルからリモートへ。recv は逆向き
    local:
      path: /data/out/invoice
    remote:
      protocol: sftp
      host: sftp.example.com
      user: uploader
      path: /upload/invoice
    include: ["*.csv"]
```

サーバーのホスト鍵は、あらかじめ `~/.ssh/known_hosts` に登録しておきます。`ssh` で一度接続すれば登録されます。

設定と接続を確認します。ファイルは転送しません。

```bash
goft -c goft.yaml test
```

何を送るかを確かめてから、実際に送ります。

```bash
goft -c goft.yaml --run-once invoice-upload --dry-run
```

```bash
goft -c goft.yaml --run-once invoice-upload
```

`--run-once` を付けなければ、有効なジョブをすべて動かし、止めるまで監視を続けます。`"0 2 * * 1-5"` のような `schedule` を設定したジョブは、[決まった時刻](docs/schedule-ja.md)に動きます。

```bash
goft -c goft.yaml
```

設定を書くときは、注釈付きの [goft.example.yaml](goft.example.yaml) をひな形にできます。systemd や Windows サービスで動かす方法は[サービスとして動かす](docs/service-ja.md)にあります。

## コマンド

| コマンド | 動作 |
|---|---|
| `goft` | 有効なジョブをすべて、止めるまで動かす |
| `goft --run-once NAME` | 1つのジョブを1回だけ実行する。繰り返し指定すれば複数を実行する |
| `goft --dry-run` | 転送・削除する対象を一覧にするだけで、実際には何もしない |
| `goft test [NAME...]` | 設定と各ジョブの接続を確認する |
| `goft jobs [NAME...]` | 設定にあるジョブの一覧を出す。ジョブを指定すると、その設定を出す |
| `goft schema` | エディタで使う、設定の JSON Schema を出力する |
| `goft completion SHELL` | bash・zsh・fish・PowerShell 用の補完スクリプトを出力する |
| `goft version` | バージョンを表示する |

終了コードは、すべて成功すれば 0、失敗したファイルがあれば 1、実行を始められないか終えられなければ 2 です。詳しくは[コマンドと出力](docs/commands-ja.md)を参照してください。

## プロトコル

| `protocol` | 既定のポート | 設定ファイル以外の資格情報 |
|---|---|---|
| `sftp` | 22 | `~/.ssh/config`、ssh-agent、`~/.ssh` の鍵 |
| `ftp` | 21 | `~/.netrc` |
| `ftps` | 21（`implicit_tls` のときは 990） | `~/.netrc` |
| `smb` | 445 | なし |
| `local` | なし | 不要 |

Windows では、どのサーバーのユーザー名とパスワードも資格情報マネージャーから取れます。また、どの値も `${NAME}` と書けば環境変数から取るので、設定ファイルにパスワードを書く必要はありません。

## ドキュメント

| ページ | 内容 |
|---|---|
| [設定](docs/configuration-ja.md) | 全設定と既定値、設定ファイルの探し方と検査、エディタでの検証、バージョンアップ |
| [コマンドと出力](docs/commands-ja.md) | コマンド、フラグ、終了コード、画面の表示 |
| [サービスとして動かす](docs/service-ja.md) | systemd、Windows、ロック、停止 |
| [決まった時刻に動かす](docs/schedule-ja.md) | cron 式と、cron、systemd timer、Windows のタスク スケジューラの使い方 |
| [ファイルが転送される流れ](docs/transfer-ja.md) | 対象の選び方、検証、名前の変更、再試行 |
| [転送先を同じ状態に保つ](docs/sync-ja.md) | `on_exists: update` と `delete_extraneous` |
| [サーバーへの接続](docs/connections-ja.md) | 資格情報、FTP、FTPS、SMB、ローカルのコピー、タイムアウト、帯域 |
| [SFTP](docs/sftp-ja.md) | 鍵、ssh-agent、ホスト鍵、`~/.ssh/config` |
| [ログ](docs/logging-ja.md) | レコード、項目、レベル、ローテーション、検索 |
| [困ったときは](docs/troubleshooting-ja.md) | 症状ごとの原因と対処 |
| [開発](docs/development-ja.md) | ビルド、テスト、リリース |

コマンドの概要は `go doc github.com/Max0n-1027/goft` でも読めます。各パッケージの説明は、リポジトリで `go doc ./internal/...` のように指定して表示します。

## 知っておきたい制限

- goft は一定の間隔でディレクトリを調べます。ファイルシステムの通知は使いません。既定の設定では、書き終わったファイルを 5〜10 秒で見つけます。
- 転送するのは通常のファイルだけです。シンボリックリンクやデバイスなどは対象になりません。
- アクセス権と所有者はコピーしません。更新日時をコピーするのは `on_exists: update` のときだけです。
- 途中で切れた転送は、ファイルの先頭からやり直します。
- `~/.ssh/config` の `ProxyJump` と `ProxyCommand` には対応していません。

## ライセンス

[MIT](LICENSE)

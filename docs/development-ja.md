# 開発

[English](development.md) · [ドキュメント](README-ja.md)

必要なのは Go 1.25 以降だけです。goft はすべて Go で書かれているので、どの環境でも、ほかの環境用の実行ファイルを作れます。

## 構成

| パス | 内容 |
|---|---|
| `main.go`、`doc.go` | 起動処理と、`go doc` の文章 |
| `cmd` | コマンドライン、サービス、Windows サービス |
| `internal/config` | 設定の読み込み、検査、記録 |
| `internal/engine` | 転送の周期。計画、ワーカー、再試行、削除 |
| `internal/scan` | ファイルを選び、書き終わるのを待つ |
| `internal/schedule` | cron 式を読み、次に動く時刻を求める |
| `internal/fsys` | ローカルのディレクトリと全プロトコルに共通のファイルシステムのインターフェイス。資格情報、タイムアウト、帯域も扱う |
| `internal/verify`、`internal/postact`、`internal/lock` | 検証、転送後の転送元の扱い、ジョブとログのロック |
| `internal/logging`、`internal/console`、`internal/i18n` | JSON のログ、画面表示、翻訳 |
| `internal/sftptest`、`internal/ftptest`、`internal/nettest` | テスト用のサーバー |
| `schema` | JSON Schema。実行ファイルに埋め込む |

各パッケージの説明は `go doc` で読めます。

```bash
go doc ./internal/engine
```

## テスト

```bash
go test -race ./...
```

サーバーもネットワークも要りません。SFTP・FTP・FTPS のサーバーをテストの中で動かします。Linux・macOS・Windows で同じテストを使い、特定の OS だけのテストはその OS でだけビルド・実行します。

SMB には、このようなサーバーがありません。実際のサーバーを使うテストで確かめます。ほかのプロトコルでも、実際のサーバーの動作はこのテストで確かめます。書き込んでよいディレクトリを指定してください。

```bash
GOFT_LIVE_PROTOCOL=sftp GOFT_LIVE_HOST=server GOFT_LIVE_USER=user GOFT_LIVE_PASSWORD=secret GOFT_LIVE_PATH=/home/user/goft-test GOFT_LIVE_KNOWN_HOSTS=$HOME/.ssh/known_hosts go test -count=1 ./internal/fsys -run Live -v
```

| 変数 | |
|---|---|
| `GOFT_LIVE_PROTOCOL` | `sftp`・`ftp`・`ftps`・`smb` |
| `GOFT_LIVE_HOST`、`GOFT_LIVE_PORT`、`GOFT_LIVE_PATH` | サーバーとディレクトリ |
| `GOFT_LIVE_USER`、`GOFT_LIVE_PASSWORD` | アカウント |
| `GOFT_LIVE_KNOWN_HOSTS` | `sftp` 用 |
| `GOFT_LIVE_CA_FILE`、`GOFT_LIVE_IMPLICIT_TLS` | `ftps` 用 |
| `GOFT_LIVE_SHARE`、`GOFT_LIVE_DOMAIN` | `smb` 用 |

この方法で、OpenSSH・vsftpd・Samba に対して確かめています。

次の2つは、実行した Windows マシンの状態を変えるため、指定したときだけ動きます。2つ目には管理者の権限が必要です。

```powershell
$env:GOFT_WINCRED_TEST = 1; go test -count=1 ./internal/fsys -run Credential -v
$env:GOFT_EVENTLOG_TEST = 1; go test -count=1 ./cmd -run EventSource -v
```

## ビルドとリリース

```bash
go build .
```

`build.sh` は、全環境か指定した環境の実行ファイルを `build/<os>/<arch>/` に作り、バージョンを埋め込みます。`package.sh` は、さらにアーカイブと `SHA256SUMS` を `dist/` に作ります。使い方は、どちらも `--help` で分かります。

```bash
VERSION=v1.0.0 ./package.sh linux/amd64 windows/amd64
```

GitHub では、`.github/workflows/release.yml` が gofmt・go vet・テストを実行し、通れば `package.sh` が作ったものを公開します。

- `v*` のタグはリリースになります。
- `main` への push は、毎回 `main-<日付>-<コミット>` というプレリリースになります。残すのは新しい5つだけです。

## 設定やメッセージを変えるとき

設定を増やすときは、`internal/config`、`schema/goft.schema.json`、[設定](configuration-ja.md)の3か所に加えます。最初の2つが一致していることは、テストが確かめます。

人が読む文章は、コードに英語で書き、日本語訳を `internal/i18n/ja.go` に加えます。訳がなければテストが失敗します。ログは翻訳しません。

## ドキュメント

どのページも英語で書き、日本語に訳します（`-ja`）。変えるときは両方を一緒に変えてください。

出力の例は手で書かず、実行して得たものを使います。次のテストがディレクトリに書き出します。

```bash
mkdir -p /tmp/sample/en /tmp/sample/ja
```

```bash
GOFT_LOG_SAMPLE=/tmp/sample/en go test ./cmd -run TestGenerate -count=1
```

```bash
GOFT_LOG_SAMPLE=/tmp/sample/ja GOFT_SAMPLE_LANG=ja go test ./cmd -run TestGenerate -count=1
```

`goft jobs` の出力、サービスのログ、中断した実行の例だけは、手作業で実行して得ました。

YAML の例がスキーマに合っていることと、引用したログのレコードがその周期のものであることは、普段のテストで確かめています。

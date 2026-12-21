# サーバーへの接続

[English](connections.md) · [ドキュメント](README-ja.md)

資格情報、SFTP 以外のプロトコル、接続の制限について説明します。SFTP は[別のページ](sftp-ja.md)にあります。接続に使う設定とその出どころは `goft test` で確かめられます。

## 資格情報

`user` と `password` は、次の順に探して最初に見つかったものを使います。

1. 設定ファイル
2. Windows では資格情報マネージャー
3. `sftp` では `~/.ssh/config`（ユーザー名のみ）、`ftp` と `ftps` では `~/.netrc`

SFTP は鍵でも認証します。ユーザー名がどこにもなければ、goft を動かしているアカウントの名前を使います。FTP にはこのような代わりがなく、匿名でログインすることもありません。

### 環境変数

どの値にも `${NAME}` と書けるので、パスワードをファイルに書く必要はありません。

```yaml
      user: uploader
      password: ${INVOICE_PASSWORD}
```

変数が設定されていなければ、goft は起動しません。

### netrc

`ftp` と `ftps` は `~/.netrc`（Windows では `%USERPROFILE%\.netrc`）を読みます。`netrc_file` か環境変数 `NETRC` で、別のファイルを指定できます。

```
machine invoice-ftp
login uploader
password secret
```

ジョブに `user` を書いた場合は、`login` がその名前のエントリか、`login` のないエントリだけを使います。`default` のエントリは、専用のエントリがないホストに使います。Linux と macOS では、ほかのユーザーがファイルを読めると警告を出します。`chmod 600 ~/.netrc` で直せます。

### Windows の資格情報マネージャー

goft を動かすアカウントで、サーバーごとに `goft:<protocol>://<host>` という名前のエントリを登録します。

```
cmdkey /generic:goft:ftp://invoice-ftp /user:uploader /pass:secret
cmdkey /generic:goft:smb://fileserver /user:svc-transfer /pass:secret
```

`<host>` は、ジョブの `host` に書いたとおりの名前です。別の名前のエントリを使うには、`credential_target` に書きます。エクスプローラーや `net use` で Windows が保存した共有フォルダーの資格情報は Windows 専用なので、goft からは使えません。

## FTP

```yaml
    remote:
      protocol: ftp
      host: invoice-ftp
      path: /upload/invoice
```

FTP では、パスワードもファイルも暗号化されません。サーバーが対応していれば、`ftps` か `sftp` を使ってください。

データ接続はパッシブモードです。サーバーが示したポートに、goft から接続します。

## FTPS

`ftps` は、ログイン・一覧・ファイルを TLS 1.2 以降で暗号化した FTP です。SSH サーバーが使う SFTP とは別のものです。

```yaml
    remote:
      protocol: ftps
      host: ftp.example.com
      path: /upload/invoice
```

**明示的か暗黙的か。** goft はポート 21 に接続し、`AUTH TLS` で TLS に切り替えます。ほとんどのサーバーはこの方式です。ポート 990 で最初から TLS を使うサーバーには、`implicit_tls: true` を設定します。

**証明書は必ず検証します。** 証明書は `host` の名前に対して有効で、システムが信頼する CA の署名がなければなりません。社内の CA を使っている場合や、サーバーが自己署名の証明書を使っている場合は、信頼する証明書を PEM ファイルで指定します。

```yaml
      ca_file: /etc/goft/company-ca.pem
```

このジョブでは、システムの CA の代わりにこのファイルを使います。検証できないサーバーや TLS を拒むサーバーには、パスワードを送りません。この動作を変える設定はありません。

サーバーが示す証明書と、ファイルのフィンガープリントは、次のように調べられます。

```bash
openssl s_client -connect ftp.example.com:21 -starttls ftp -showcerts </dev/null
```

```bash
openssl x509 -in company-ca.pem -noout -fingerprint -sha256
```

ファイルを信頼する前に、フィンガープリントをサーバーの管理者から聞いたものと照らし合わせてください。

**TLS セッションの再利用。** vsftpd、FileZilla Server、ProFTPD などは、データ接続のたびにログイン時の TLS セッションを再開するよう求めます。goft はセッションチケットで再開します。TLS 1.2 のセッションをセッション ID でしか再開できないサーバーとは合いません。[困ったときは](troubleshooting-ja.md#ftp-と-ftps)を参照してください。

**ファイアウォール。** 制御接続が暗号化されていると、ファイアウォールは開けるべきポートを読み取れません。サーバーのパッシブポートの範囲を開けておく必要があります。

## SMB

```yaml
    remote:
      protocol: smb
      host: fileserver
      share: shared
      path: invoice/in          # 共有の中のパス
      user: svc-transfer
      password: ${SMB_PASSWORD}
      domain: EXAMPLE           # アカウントに必要なときだけ
```

goft が共有に直接接続するので、マウントしておく必要はありません。認証は NTLM で行います。Kerberos には対応していません。

## ローカルの別のディレクトリ

```yaml
    remote:
      protocol: local
      path: /backup/invoice
```

`protocol: local` では、リモート側がこのマシンの別のディレクトリになります。マウントしたネットワーク共有でも構いません。一時的な名前、検証、再試行、ログは、サーバーのときと同じです。2つのディレクトリは別々でなければならず、一方がもう一方の中にある設定はエラーになります。`goft test` では、接続の代わりにこのディレクトリを確かめます。

```console
設定          /etc/goft/goft.yaml     OK

ジョブ        invoice-archive         send
ローカル      /data/out/invoice       OK  読み書き可能
解決          path = /backup/invoice  (yaml)
リモート      /backup/invoice         OK
送信（書込）  書き込み可能            OK
```

## サーバー上のパス

`remote.path` は、サーバーの OS が何であっても `/` で区切ります。sftp と ftp では、`/` で始まらないパスはログイン直後のディレクトリが基準になります。`~` は展開しません。

`send` のジョブは、`remote.path` がなければ作ります。`recv` のジョブでは、あらかじめ存在していなければなりません。

## 大文字と小文字

転送先にすでにあるファイルを見つけるためにも、2つのファイルを1つの名前に重ねて書かないためにも、リモート側が `A.csv` と `a.csv` を同じ名前とみなすかどうかを知る必要があります。

| リモート側 | goft の想定 |
|---|---|
| `smb` | 同じ名前 |
| `sftp`・`ftp`・`ftps` | 別の名前 |
| `local` | Windows と macOS では同じ名前、それ以外では別の名前 |

実際と違うときは `case_insensitive` で指定します。たとえば、Windows の OpenSSH には `true` を設定します。

## タイムアウト

- `connect_timeout`（30 秒）は、接続が使えるようになるまでのすべてにかかる時間の上限です。ssh-agent への問い合わせ、TCP、TLS か SSH、認証を含みます。
- `io_timeout`（5 分）は、goft が待っている接続にデータがまったく流れない状態を許す時間です。これを過ぎると接続を切り、新しい接続でそのファイルをやり直します。転送にかかる時間を制限するものではありません。データが流れているかぎり、大きなファイルも途中で切りません。

## 帯域を制限する

`bandwidth_limit_mibs` は、1つのジョブが1秒間に流すファイルデータの上限（MiB/s）です。すべてのワーカーの合計にかかります。`0.5` のような小数も使えます。

検証のために読み戻すデータも数えます。`verify: hash` では、ファイルは実質的に上限の約半分の速さで転送されます。ディレクトリの一覧は数えません。

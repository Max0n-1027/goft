# FTPS で転送する

`protocol: ftps` は、ログインとすべてのファイルを TLS で暗号化した FTP です。平文の FTP
ではなく、FTP over TLS（「FTPS」「FTP over SSL」「FTPES」などと呼ばれます）を提供している
サーバーに使います。SFTP はまったく別のプロトコルで、SSH サーバーが話すものです。そちらには
`protocol: sftp` を使います。

```yaml
jobs:
  - name: invoice-upload
    direction: send
    local:
      path: /data/out/invoice
    remote:
      protocol: ftps
      host: ftp.example.com
      user: uploader
      password: ${GOFT_FTP_PASSWORD}
      path: /upload/invoice
```

ジョブのそれ以外の部分は `ftp` と同じです。走査も検証もログも、資格情報の取り方も変わりません。
`user` と `password` は、ジョブの設定、`~/.netrc`（Windows では `%USERPROFILE%\.netrc`）、
Windows ではプロトコル名を含む資格情報マネージャーのエントリーから取ります。

```
cmdkey /generic:goft:ftps://ftp.example.com /user:uploader /pass:secret
```

## 明示的 TLS と暗黙的 TLS

FTP サーバーが TLS を提供する方法は 2 通りあります。どちらなのかは、サーバーの説明書か
管理者が教えてくれます。

- **明示的 TLS** が一般的な方法で、`protocol: ftps` はこれを使います。goft は平文の FTP と
  同じくポート 21 に接続し、`AUTH TLS` で TLS を求めてから、ログインします。
- **暗黙的 TLS** は古い方法で、サーバーは最初の 1 バイトから TLS で話します。ポートは 990 です。
  これしか受け付けないサーバーには `implicit_tls: true` を設定します。

```yaml
    remote:
      protocol: ftps
      host: ftp.example.com
      implicit_tls: true          # 最初から TLS。ポートは 990
      path: /upload/invoice
```

どちらの既定のポートも、ほかのプロトコルと同じく `port` で変えられます。

どちらの方法でも、ファイルや一覧を運ぶデータ接続も暗号化します。goft は常にそれを求め
（`PROT P`）、平文のままにする設定はありません。

TLS を話さないサーバーには、決してログインしません。`AUTH TLS` を断られたときや、暗黙的 TLS
のポートで TLS の応答がないときは、ユーザー名とパスワードを送る前に接続を失敗にします。
ftps のジョブが平文の FTP に切り替えることはありません。

## 証明書の検証

サーバーは証明書で身元を示します。goft が受け入れるのは、次の両方を満たす証明書だけです。

- `host` の名前が書かれていること。`host` が IP アドレスなら、その IP アドレスです。
- このマシンが信頼する認証局（CA）の署名があること。信頼する CA は、Web ブラウザーと同じく
  システムの証明書ストアのものです。Windows の証明書ストア、macOS のキーチェーン、Linux
  ディストリビューションの CA バンドルがこれに当たります。

公的な CA が発行した証明書のサーバーなら、ほかに設定は要りません。社内の FTPS サーバーでは、
自社の CA が発行した証明書や、自己署名の証明書を使っていることがよくあります。その場合は、
信頼する証明書を入れた PEM ファイルを `ca_file` に指定します。

```yaml
    remote:
      protocol: ftps
      host: ftp.example.com
      ca_file: /etc/goft/company-ca.pem
      path: /upload/invoice
```

- ファイルには証明書を 1 つでも複数でも入れられます。どれも `-----BEGIN CERTIFICATE-----` と
  `-----END CERTIFICATE-----` で囲みます。
- システムの証明書ストアに**加えて**ではなく、その**代わりに**信頼します。ジョブが信頼するのは
  ファイルにある CA だけで、ほかは信頼しません。
- 自己署名の証明書なら、サーバーの証明書そのものをファイルに入れます。その証明書は、そこに
  書かれた名前に対してだけ信頼されます。
- 相対パスは、goft が読むほかのファイルと同じく、それを書いた設定ファイルのディレクトリを
  基準にします。

CA の証明書はサーバーの管理者からもらってください。それができないときは、`openssl` で
サーバーが提示する証明書を見られます。表示された証明書の最後のものを `ca_file` に入れます。
これは CA の証明書か、自己署名ならサーバー自身の証明書です。

```bash
openssl s_client -connect ftp.example.com:21 -starttls ftp -showcerts </dev/null   # 明示的 TLS
openssl s_client -connect ftp.example.com:990 -showcerts </dev/null                # 暗黙的 TLS
```

ここに表示されるのは、ネットワーク越しに、応答した相手から届いたものです。信頼する前に、
フィンガープリントをサーバーの管理者に確かめてください。

```bash
openssl x509 -in company-ca.pem -noout -fingerprint -sha256
```

検証を省く設定はありません。検証できない証明書では、ジョブはそのサーバーと、同じアドレスで
応答するほかの何かとを見分けられません。goft はそこにパスワードを送りません。

## goft test の表示

`goft test` は、解決したほかの値と並べて接続の暗号化のしかたを表示し、それから接続します。
次の例は、`implicit_tls` と `ca_file` を設定したジョブを goft のテスト用サーバーに対して
実行したときのもので、パス・ホスト名・ポート・ユーザー名を書き換えています。

```console
設定          /etc/goft/goft.yaml                        OK

ジョブ        invoice-upload                             send
ローカル      /data/out/invoice                          OK  読み書き可能
解決          host = ftp.example.com                     (yaml)
解決          port = 990                                 (yaml)
解決          implicit_tls = true                        (yaml)
解決          ca_file = /etc/goft/company-ca.pem         (yaml)
解決          user = uploader                            (yaml)
解決          password = REDACTED                        (yaml)
接続          ftps://ftp.example.com:990/upload/invoice  OK
送信（書込）  書き込み可能                               OK
```

証明書が、ジョブの信頼しない CA のものだと接続は失敗し、どうすればよいかをエラーで示します。
同じように採取して書き換えた例です。

```console
設定      /etc/goft/goft.yaml     OK

ジョブ    invoice-upload          send
ローカル  /data/out/invoice       OK  読み書き可能
解決      host = ftp.example.com  (yaml)
解決      port = 21               (yaml)
解決      implicit_tls = false    (default)
解決      user = uploader         (yaml)
解決      password = REDACTED     (yaml)
接続      ftps                    失敗  ftp.example.com:21 に uploader としてログインできません: tls: failed to verify certificate: x509: certificate signed by unknown authority: サーバー証明書がプライベート CA の署名なら、remote.ca_file にその CA の証明書を指定してください
```

明示的 TLS では、ハンドシェイクはログインのときに行われます。そのためメッセージは
ログインできないという形になります。別の名前の証明書なら `x509: certificate is valid for …,
not …`、期限切れの証明書ならそのことがエラーに表示されます。

## 平文の FTP と違う点

**TLS セッションの再利用。** データ接続はそれぞれ、制御接続の TLS セッションを再開します。
vsftpd、FileZilla Server、ProFTPD は既定でこれを要求し、ログインしたクライアント以外が
データ接続を開けないようにしています。goft は TLS のセッションチケットで再開します。Go が
セッションを再開する方法はこれだけです。TLS 1.2 のセッションをセッション ID でしか再開せず、
しかも再利用を要求するサーバーは、すべての転送を拒否します。vsftpd なら
`522 SSL connection failed: session reuse required` と応答します。サーバー側で TLS 1.3
かセッションチケットを有効にすれば解消します。

**ファイアウォール。** 制御接続を読んで FTP のデータ用ポートを開けるファイアウォール（FTP ALG、
「FTP インスペクション」）は、暗号化された制御接続を読めません。代わりに、サーバーの
パッシブモード用のポート範囲を goft に向けて開けておく必要があります。

**TLS 1.2 以上。** goft はそれより古い版では接続しません。

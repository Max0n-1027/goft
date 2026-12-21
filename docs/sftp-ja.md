# SFTP

[English](sftp.md) · [ドキュメント](README-ja.md)

goft は `ssh` とほぼ同じように、`~/.ssh/config` を読み、ssh-agent を使い、`known_hosts` を照合します。`ssh invoice-sftp` で何も聞かれずに接続できるなら、普通は次の設定だけで動きます。

```yaml
    remote:
      protocol: sftp
      host: invoice-sftp        # Host の別名も使える
      path: /upload/invoice
```

それぞれの設定がどの値になり、どこから来たかは `goft test` で分かります。

## 設定の出どころ

ジョブに書いた値が優先で、次に `~/.ssh/config`、`/etc/ssh/ssh_config`、既定値の順です。`host` だけは例外で、別名に `HostName` があればそこに接続します。

使うディレクティブは `HostName`、`Port`、`User`、`IdentityFile`、`IdentitiesOnly`、`IdentityAgent`、`UserKnownHostsFile`、`StrictHostKeyChecking` です。

- `ProxyJump` と `ProxyCommand` には対応していません。警告を出し、直接接続します。
- `Match` は `Match host` と `Match all` だけを解釈します。既定のファイルにそれ以外の `Match` があると、警告を出してそのファイル全体を読み飛ばします。中の設定は1つも使いません。
- `ssh_config_file` を指定すると、2つの既定のファイルの代わりにそれだけを読みます。読めないか解釈できなければ、ジョブは始まりません。
- `use_ssh_config: false` にすると、どれも読みません。

## 鍵

**ジョブに `private_key` を書いたとき**は、その鍵だけを使います。パスフレーズがあるなら、ssh-agent がその鍵を持っているか、`private_key_passphrase` を設定している必要があります。どちらでもなければジョブは失敗します。

```yaml
      private_key: ~/.ssh/id_invoice
      private_key_passphrase: ${INVOICE_KEY_PASSPHRASE}
```

**書かなかったとき**は、`~/.ssh/config` の `IdentityFile` を使います。それもなければ、`~/.ssh/id_ed25519` と `~/.ssh/id_rsa` です。どちらの場合も ssh-agent の鍵を併せて使います。パスフレーズが分からない鍵ファイルは、警告を出して飛ばします。

鍵は次の順に試し、`password` は最後に試します。

1. 鍵ファイルのうち、ssh-agent も持っているもの。署名はエージェントが行います
2. エージェントのその他の鍵。`IdentitiesOnly yes` があれば使いません
3. エージェントが持っていない鍵ファイル

サーバーは、いくつか（多くは 6 個）の鍵を試すと接続を打ち切ります。エージェントに鍵がたくさんあるなら、使う鍵を `private_key` で指定してください。

対応しているのは公開鍵認証とパスワード認証だけです。キーボード対話認証や Kerberos 認証しか受け付けないサーバーには接続できません。

## ssh-agent

エージェントを使えば、パスフレーズを goft の設定のどこにも書かずに鍵を使えます。

```console
設定          /etc/goft/goft.yaml                                        OK

ジョブ        invoice-upload                                             send
ローカル      /data/out/invoice                                          OK  読み書き可能
解決          host = invoice-sftp                                        (yaml)
解決          port = 22                                                  (yaml)
解決          user = uploader                                            (yaml)
解決          ssh_agent = /run/user/1000/ssh-agent.sock (鍵を 2 本保持)  (env)
解決          known_hosts = /home/svc-transfer/.ssh/known_hosts          (yaml)
接続          sftp://invoice-sftp:22/upload/invoice                      OK
送信（書込）  書き込み可能                                               OK
```

エージェントは次の順に探し、最初に設定されているものに決めます。

1. `use_ssh_agent: false`。エージェントを使わない
2. ジョブの `ssh_agent`。ソケット、または Windows の名前付きパイプ
3. `~/.ssh/config` の `IdentityAgent`。パス、`SSH_AUTH_SOCK`、`$NAME`、`none` のどれか
4. 環境変数 `SSH_AUTH_SOCK`
5. Windows では OpenSSH Authentication Agent サービス（`\\.\pipe\openssh-ssh-agent`）

`private_key` があれば、エージェントからはその鍵だけを使います。

```console
設定          /etc/goft/goft.yaml                                                           OK

ジョブ        invoice-upload                                                                send
ローカル      /data/out/invoice                                                             OK  読み書き可能
解決          host = invoice-sftp                                                           (yaml)
解決          port = 22                                                                     (yaml)
解決          user = uploader                                                               (yaml)
解決          private_key = /home/svc-transfer/.ssh/id_invoice                              (yaml)
解決          ssh_agent = /run/user/1000/ssh-agent.sock (保持する鍵 2 本のうち 1 本を使用)  (env)
解決          known_hosts = /home/svc-transfer/.ssh/known_hosts                             (yaml)
接続          sftp://invoice-sftp:22/upload/invoice                                         OK
送信（書込）  書き込み可能                                                                  OK
```

エージェントに接続できないときは警告を出し、エージェントなしで続けます。

```console
設定          /etc/goft/goft.yaml                                OK

ジョブ        invoice-upload                                     send
ローカル      /data/out/invoice                                  OK  読み書き可能
解決          host = invoice-sftp                                (yaml)
解決          port = 22                                          (yaml)
解決          user = uploader                                    (yaml)
解決          password = REDACTED                                (yaml)
解決          known_hosts = /home/svc-transfer/.ssh/known_hosts  (yaml)
警告          /run/user/1000/ssh-agent.sock の ssh-agent を使えないため、その鍵は使いません: dial unix /run/user/1000/ssh-agent.sock: connect: no such file or directory
接続          sftp://invoice-sftp:22/upload/invoice              OK
送信（書込）  書き込み可能                                       OK
```

**サービス**にはログインセッションがないため、`SSH_AUTH_SOCK` もありません。サービスと同じアカウントでエージェントを動かして、そのソケットを `ssh_agent` に書くか、ジョブ専用の鍵ファイルを用意してください。

**Windows** では、管理者として開いた PowerShell で一度だけエージェントのサービスを始め、goft を動かすアカウントで鍵を追加します。エージェントは、アカウントごとに鍵を分けて持つためです。

```powershell
Set-Service ssh-agent -StartupType Automatic
Start-Service ssh-agent
ssh-add $env:USERPROFILE\.ssh\id_ed25519
```

## ホスト鍵

goft が接続するのは、ホスト鍵が `known_hosts` にあるサーバーだけです。確認を求めることはなく、知らないサーバーはエラーになります。

照合するファイルは、ジョブの `known_hosts`、`~/.ssh/config` の `UserKnownHostsFile`、`~/.ssh/known_hosts` の順に決まります。サーバーを登録するには、goft を動かすアカウントで一度 `ssh` で接続し、表示されるフィンガープリントを確かめてください。

| 設定 | 登録されていないサーバー | 鍵が変わったサーバー |
|---|---|---|
| 既定 | 拒否 | 拒否 |
| `~/.ssh/config` の `StrictHostKeyChecking accept-new` | 受け入れて記録 | 拒否 |
| `StrictHostKeyChecking no`、またはジョブの `insecure_skip_host_key_check: true` | 受け入れる | 受け入れる |

下の2つでは、ログに警告を出します。照合しなければ、本物のサーバーと、なりすましたサーバーを見分けられません。最後の設定は、試すときだけにしてください。
